package importer

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	"toolpocket/internal/store"
)

type openAPIConverter struct {
	*parseCtx
	root map[string]any
	v2   bool
	opts Options
	mod  *store.Module
	// Reference expansion and generated samples count against the same work
	// and byte budgets as direct parsing.
	work        int
	bytes       int
	sampleBytes int
	schemas     map[string]bool
	tagFolders  map[string]string
}

func convertOpenAPI(root map[string]any, format Format, opts Options, ctx *parseCtx) (store.Module, []Warning) {
	v2 := format == FormatSwagger
	if v2 {
		if str(root, "swagger", "$") != "2.0" {
			fail("unsupported_version", "$.swagger")
		}
	} else {
		version := str(root, "openapi", "$")
		if !strings.HasPrefix(version, "3.0.") && !strings.HasPrefix(version, "3.1.") {
			fail("unsupported_version", "$.openapi")
		}
		parts := strings.Split(version, ".")
		if len(parts) != 3 {
			fail("unsupported_version", "$.openapi")
		}
		if _, err := strconv.ParseUint(parts[2], 10, 32); err != nil {
			fail("unsupported_version", "$.openapi")
		}
	}
	info := obj(root["info"], "$.info")
	title := str(info, "title", "$.info")
	if strings.TrimSpace(title) == "" {
		fail("invalid_structure", "$.info.title")
	}
	if opts.DocumentURL != "" && !validDocumentURL(opts.DocumentURL) {
		fail("invalid_source_url", "$")
	}

	mod := store.Module{
		ID:   store.NewID("mod"),
		Name: title,
		Auth: store.Auth{Type: store.AuthNone},
	}
	a := &openAPIConverter{
		parseCtx:   ctx,
		root:       root,
		v2:         v2,
		opts:       opts,
		mod:        &mod,
		schemas:    map[string]bool{},
		tagFolders: map[string]string{},
	}
	ctx.warn("openapi_review", "$")

	rootSecurity, hasRootSecurity := root["security"]
	var rootAuth store.Auth
	rootAuthResolved := false
	if hasRootSecurity {
		_ = arr(rootSecurity, "$.security")
	}

	paths := obj(root["paths"], "$.paths")
	pathNames := sortedKeys(paths)
	for i, path := range pathNames {
		p := pathIndex("$.paths", i)
		if strings.HasPrefix(path, "x-") {
			continue
		}
		if !validAPIPath(path) || strings.ContainsAny(path, "?#\r\n") {
			fail("invalid_structure", p)
		}
		entry := a.resolveObject(paths[path], p, false)
		for _, method := range []string{"get", "post", "put", "patch", "delete", "head", "options", "trace"} {
			value, ok := entry[method]
			if !ok {
				continue
			}
			opPath := p + "." + method
			op := obj(value, opPath)
			a.node(1, opPath)

			req := store.Request{
				Method: strings.ToUpper(method),
				Body:   store.Body{Type: store.BodyNone},
				Auth:   store.Auth{Type: store.AuthNone},
			}
			reqName := str(op, "summary", opPath)
			if reqName == "" {
				reqName = str(op, "operationId", opPath)
			}
			if reqName == "" {
				reqName = req.Method + " " + path
			}
			req.URL = a.requestURL(path, entry, op, opPath)

			if v, exists := op["security"]; exists {
				_ = arr(v, opPath+".security")
				req.Auth = a.resolveAuth(v, opPath+".security")
			} else if hasRootSecurity {
				if !rootAuthResolved {
					rootAuth = a.resolveAuth(rootSecurity, "$.security")
					rootAuthResolved = true
				}
				req.Auth = rootAuth
			}

			a.applyParameters(&req, entry, op, opPath)
			if !v2 {
				if rb, exists := op["requestBody"]; exists {
					body, media := a.requestBody(rb, opPath+".requestBody")
					req.Body = body
					a.applyBodyContentType(&req, body, media)
				}
			}

			a.bytes += len(req.URL) + len(reqName) + len(req.Body.Raw)
			for _, rows := range [][]store.KV{req.Params, req.Headers, req.Body.Form} {
				for _, row := range rows {
					a.bytes += len(row.Key) + len(row.Value)
				}
			}
			if a.bytes > MaxInputBytes {
				fail("limit_exceeded", opPath)
			}
			a.checkRequest(&req, opPath)

			item := store.Item{
				Kind:    store.KindRequest,
				ID:      store.NewID("req"),
				Name:    reqName,
				Request: &req,
			}
			tag := ""
			if v, ok := op["tags"]; ok {
				tagsPath := opPath + ".tags"
				tags := arr(v, tagsPath)
				for j, value := range tags {
					s := text(value, pathIndex(tagsPath, j))
					if j == 0 {
						tag = s
					}
				}
			}
			if tag == "" {
				mod.Items = append(mod.Items, item)
				continue
			}
			folderID, found := a.tagFolders[tag]
			if !found {
				a.node(0, opPath+".tags")
				folderID = store.NewID("fld")
				a.tagFolders[tag] = folderID
				mod.Items = append(mod.Items, store.Item{
					Kind: store.KindFolder,
					ID:   folderID,
					Name: tag,
				})
			}
			item.ParentID = folderID
			mod.Items = append(mod.Items, item)
		}
	}
	if rootAuthResolved {
		mod.Auth = rootAuth
	}
	return mod, nil
}

func validDocumentURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if u.Host == "" || u.User != nil || u.Fragment != "" {
		return false
	}
	return true
}

func (a *openAPIConverter) applyBodyContentType(req *store.Request, body store.Body, media string) {
	if body.Type == "" || body.Type == store.BodyNone {
		return
	}
	if body.Type == store.BodyForm || body.Type == store.BodyMultipart {
		return
	}
	media = strings.TrimSpace(media)
	if media == "" {
		return
	}
	if strings.EqualFold(media, defaultContentType(body.Type)) {
		return
	}
	addContentTypeIfNeeded(req, media)
}

// resolveObject follows local JSON pointer references only. Missing targets in
// schema context become a null example placeholder with a notice; elsewhere
// they are rejected. External references are always rejected.
func (a *openAPIConverter) resolveObject(v any, path string, template bool) map[string]any {
	seen := map[string]bool{}
	for depth := 0; ; depth++ {
		a.work++
		if depth > maxDepth || a.work > maxRows {
			fail("limit_exceeded", path)
		}
		m := obj(v, path)
		refValue, ok := m["$ref"]
		if !ok {
			return m
		}
		ref := text(refValue, path+".$ref")
		if !strings.HasPrefix(ref, "#/") {
			fail("unsupported_reference", path+".$ref")
		}
		if seen[ref] {
			fail("unsupported_reference", path+".$ref")
		}
		seen[ref] = true
		fragment, err := url.PathUnescape(ref[2:])
		if err != nil {
			fail("unsupported_reference", path+".$ref")
		}
		var current any = a.root
		for _, rawToken := range strings.Split(fragment, "/") {
			for i := 0; i < len(rawToken); i++ {
				if rawToken[i] == '~' {
					if i+1 >= len(rawToken) || (rawToken[i+1] != '0' && rawToken[i+1] != '1') {
						fail("unsupported_reference", path+".$ref")
					}
					i++
				}
			}
			token := strings.ReplaceAll(strings.ReplaceAll(rawToken, "~1", "/"), "~0", "~")
			switch parent := current.(type) {
			case map[string]any:
				current = parent[token]
			case []any:
				idx, err := strconv.Atoi(token)
				if err != nil || idx < 0 || idx >= len(parent) {
					fail("unsupported_reference", path+".$ref")
				}
				current = parent[idx]
			default:
				fail("unsupported_reference", path+".$ref")
			}
			if current == nil {
				if template {
					a.warn("openapi_schema_incomplete", path+".$ref")
					return map[string]any{"example": nil}
				}
				fail("unsupported_reference", path+".$ref")
			}
		}
		if len(m) > 1 {
			a.warn("metadata_omitted", path)
		}
		v = current
	}
}

func (a *openAPIConverter) requestURL(path string, entry, op map[string]any, p string) string {
	if !strings.HasPrefix(path, "/") {
		a.warn("openapi_nonstandard_path", p)
		return path
	}
	host, base := "", ""
	if a.v2 {
		base = str(a.root, "basePath", "$")
		if base != "" && (!strings.HasPrefix(base, "/") || strings.ContainsAny(base, "?#\r\n")) {
			fail("invalid_structure", "$.basePath")
		}
		h := str(a.root, "host", "$")
		scheme := "https"
		if doc, err := url.Parse(a.opts.DocumentURL); err == nil && (doc.Scheme == "http" || doc.Scheme == "https") {
			scheme = doc.Scheme
		}
		schemes := a.root["schemes"]
		if v, ok := op["schemes"]; ok {
			schemes = v
		}
		if schemes != nil {
			values := arr(schemes, p+".schemes")
			if len(values) > 0 {
				scheme = text(values[0], p+".schemes[0]")
				if len(values) > 1 {
					a.warn("openapi_selection", p+".schemes")
				}
			}
			if scheme != "http" && scheme != "https" {
				fail("invalid_structure", p+".schemes")
			}
		}
		if h != "" {
			host = scheme + "://" + h
		} else if a.opts.DocumentURL != "" {
			if doc, err := url.Parse(a.opts.DocumentURL); err == nil {
				host = doc.Scheme + "://" + doc.Host
			}
		}
	} else {
		servers := a.root["servers"]
		serversPath := "$.servers"
		if v, ok := entry["servers"]; ok {
			servers = v
			if dot := strings.LastIndex(p, "."); dot >= 0 {
				serversPath = p[:dot] + ".servers"
			}
		}
		if v, ok := op["servers"]; ok {
			servers = v
			serversPath = p + ".servers"
		}
		address := "/"
		if servers != nil {
			values := arr(servers, serversPath)
			if len(values) > 0 {
				server := obj(values[0], serversPath+"[0]")
				if !hasKey(server, "url") {
					fail("invalid_structure", serversPath+"[0].url")
				}
				address = str(server, "url", serversPath+"[0]")
				if strings.TrimSpace(address) == "" {
					address = "/"
					a.warn("openapi_empty_server", serversPath+"[0].url")
				}
				if variables, ok := server["variables"]; ok {
					m := obj(variables, serversPath+"[0].variables")
					for _, key := range sortedKeys(m) {
						variable := obj(m[key], serversPath+"[0].variables")
						value := text(variable["default"], serversPath+"[0].variables.default")
						address = strings.ReplaceAll(address, "{"+key+"}", value)
					}
				}
			}
			if len(values) > 1 {
				a.warn("openapi_selection", serversPath)
			}
		}
		u, err := url.Parse(address)
		if err != nil || strings.ContainsAny(address, "{}\r\n") {
			fail("invalid_structure", serversPath)
		}
		if a.opts.DocumentURL != "" {
			document, err := url.Parse(a.opts.DocumentURL)
			if err != nil {
				fail("invalid_source_url", "$")
			}
			u = document.ResolveReference(u)
		}
		if u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https") {
			fail("invalid_structure", serversPath)
		}
		base = u.EscapedPath()
		if u.Host != "" {
			scheme := u.Scheme
			if scheme == "" {
				scheme = "https"
			}
			host = scheme + "://" + u.Host
		}
	}
	if host != "" {
		u, err := url.Parse(host)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			fail("invalid_structure", p+".servers")
		}
	}
	result := path
	if a.opts.AddBasePath {
		result = strings.TrimRight(base, "/") + result
	}
	if a.opts.AddHost {
		result = strings.TrimRight(host, "/") + result
	}
	return result
}

func validAPIPath(path string) bool {
	if strings.HasPrefix(path, "/") {
		return true
	}
	if strings.HasPrefix(path, "{{") {
		key, tail, ok := strings.Cut(path[2:], "}}")
		return ok && strings.TrimSpace(key) != "" && !strings.ContainsAny(key, "{}\r\n") && strings.HasPrefix(tail, "/")
	}
	u, err := url.Parse(path)
	if err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil {
		return true
	}
	u, err = url.Parse("http://" + path)
	if err != nil || u.User != nil || u.Hostname() == "" || u.Port() == "" {
		return false
	}
	_, err = strconv.ParseUint(u.Port(), 10, 16)
	return err == nil
}

func (a *openAPIConverter) resolveAuth(v any, path string) store.Auth {
	none := store.Auth{Type: store.AuthNone}
	if v == nil {
		return none
	}
	choices := arr(v, path)
	if len(choices) == 0 {
		return none
	}
	if len(choices) > 1 {
		a.warn("openapi_selection", path)
	}
	requirement := obj(choices[0], pathIndex(path, 0))
	if len(requirement) == 0 {
		return none
	}
	if len(requirement) != 1 {
		fail("unsupported_auth", path)
	}
	definitions := a.root["securityDefinitions"]
	defsPath := "$.securityDefinitions"
	if !a.v2 {
		components := obj(a.root["components"], "$.components")
		definitions = components["securitySchemes"]
		defsPath = "$.components.securitySchemes"
	}
	defs := obj(definitions, defsPath)
	key := sortedKeys(requirement)[0]
	_ = arr(requirement[key], path)
	scheme := a.resolveObject(defs[key], path, false)
	switch str(scheme, "type", path) {
	case "basic":
		if !a.v2 {
			fail("unsupported_auth", path)
		}
		return store.Auth{Type: store.AuthBasic, Username: "{{username}}", Password: "{{password}}"}
	case "http":
		switch strings.ToLower(str(scheme, "scheme", path)) {
		case "basic":
			return store.Auth{Type: store.AuthBasic, Username: "{{username}}", Password: "{{password}}"}
		case "bearer":
			return store.Auth{Type: store.AuthBearer, Token: "{{token}}"}
		}
	case "apiKey":
		in := str(scheme, "in", path)
		if in != "header" && in != "query" {
			fail("unsupported_auth", path)
		}
		keyName := nameValue(scheme, path)
		return store.Auth{Type: store.AuthAPIKey, Key: keyName, Value: "{{apiKey}}", In: in}
	}
	fail("unsupported_auth", path)
	return none
}

func (a *openAPIConverter) applyParameters(r *store.Request, entry, op map[string]any, path string) {
	var parameters []map[string]any
	positions := map[string]int{}
	for _, m := range []map[string]any{entry, op} {
		if v, ok := m["parameters"]; ok {
			paramPath := path + ".parameters"
			for i, value := range arr(v, paramPath) {
				p := pathIndex(paramPath, i)
				param := a.resolveObject(value, p, false)
				key := str(param, "in", p) + "\x00" + nameValue(param, p)
				if at, exists := positions[key]; exists {
					parameters[at] = param
				} else {
					positions[key] = len(parameters)
					parameters = append(parameters, param)
				}
			}
		}
	}
	for i, param := range parameters {
		p := pathIndex(path+".parameters", i)
		key, in := nameValue(param, p), str(param, "in", p)
		if a.v2 && in == "body" {
			if r.Body.Type != store.BodyNone {
				fail("unsupported_body", p)
			}
			media := a.consumes(op, path)
			if !jsonMedia(media) && media != "" {
				fail("unsupported_body", p)
			}
			schema := obj(param["schema"], p+".schema")
			r.Body = store.Body{Type: store.BodyJSON, Raw: jsonTextValue(a.sample(schema, p+".schema", 0), p)}
			if !strings.EqualFold(media, "application/json") {
				addContentTypeIfNeeded(r, media)
			}
			continue
		}
		schema := param
		if !a.v2 {
			schema = a.resolveObject(param["schema"], p+".schema", false)
		}
		if !a.v2 && a.schemaType(schema, p+".schema") == "object" && in == "query" {
			a.objectQuery(r, param, schema, p)
			continue
		}
		value, present := param["example"]
		if !present {
			value, present = schema["example"]
		}
		if !present {
			value, present = schema["default"]
		}
		if !present {
			value = a.sample(schema, p+".schema", 0)
		}
		disabled := !boolean(param, "required", p) && !present
		typeName := a.schemaType(schema, p+".schema")
		if typeName == "object" {
			fail("unsupported_parameter", p)
		}
		if _, isObject := value.(map[string]any); isObject {
			fail("unsupported_parameter", p)
		}
		values := []string{lexical(value)}
		if array, ok := value.([]any); ok {
			values = nil
			for _, v := range array {
				switch v.(type) {
				case map[string]any, []any:
					fail("unsupported_parameter", p)
				}
				values = append(values, lexical(v))
			}
			format := str(param, "collectionFormat", p)
			repeated := (a.v2 && format == "multi") ||
				(!a.v2 && in == "query" && (!hasKey(param, "explode") || boolean(param, "explode", p)))
			if !repeated {
				separator := ","
				switch format {
				case "", "csv":
				case "ssv":
					separator = " "
				case "tsv":
					separator = "\t"
				case "pipes":
					separator = "|"
				default:
					fail("unsupported_parameter", p)
				}
				values = []string{strings.Join(values, separator)}
			}
		}
		if style := str(param, "style", p); style != "" && !(in == "query" && style == "form" || (in == "path" || in == "header") && style == "simple") {
			fail("unsupported_parameter", p)
		}
		if boolean(param, "allowReserved", p) {
			fail("unsupported_parameter", p)
		}
		rowType := paramTypeForStore(typeName)
		if typeName == "array" {
			// Each row is one scalar element (or the joined value), not a JSON
			// array, so typed validation must stay as string.
			rowType = ""
		}
		switch in {
		case "path":
			if len(values) != 1 || !boolean(param, "required", p) {
				fail("unsupported_parameter", p)
			}
			if strings.Contains(r.URL, "{"+key+"}") {
				r.URL = strings.ReplaceAll(r.URL, "{"+key+"}", "{{"+key+"}}")
				a.warn("openapi_path_variable_requires_value", p)
			}
		case "query", "header":
			for _, value := range values {
				row := store.KV{ID: store.NewID("kv"), Key: key, Value: value, Type: rowType, Enabled: !disabled}
				if in == "query" {
					r.Params = append(r.Params, row)
				} else {
					r.Headers = append(r.Headers, row)
				}
			}
		case "formData":
			if !a.v2 {
				fail("unsupported_body", p)
			}
			media := a.consumes(op, path)
			if typeName == "file" {
				if !strings.EqualFold(media, "multipart/form-data") {
					fail("unsupported_body", p)
				}
				if r.Body.Type != store.BodyNone && r.Body.Type != store.BodyMultipart {
					fail("unsupported_body", p)
				}
				r.Body.Type = store.BodyMultipart
				r.Body.Form = append(r.Body.Form, store.KV{ID: store.NewID("kv"), Key: key, IsFile: true, Enabled: false})
				continue
			}
			switch {
			case strings.EqualFold(media, "multipart/form-data"):
				if r.Body.Type != store.BodyNone && r.Body.Type != store.BodyMultipart {
					fail("unsupported_body", p)
				}
				r.Body.Type = store.BodyMultipart
				for _, value := range values {
					r.Body.Form = append(r.Body.Form, store.KV{ID: store.NewID("kv"), Key: key, Value: value, Enabled: !disabled})
				}
			case strings.EqualFold(media, "application/x-www-form-urlencoded"):
				if r.Body.Type != store.BodyNone && r.Body.Type != store.BodyForm {
					fail("unsupported_body", p)
				}
				r.Body.Type = store.BodyForm
				for _, value := range values {
					r.Body.Form = append(r.Body.Form, store.KV{ID: store.NewID("kv"), Key: key, Value: value, Enabled: !disabled})
				}
			default:
				fail("unsupported_body", p)
			}
		default:
			fail("unsupported_parameter", p)
		}
	}
	if strings.Contains(strings.ReplaceAll(strings.ReplaceAll(r.URL, "{{", ""), "}}", ""), "{") {
		a.warn("path_variables_unresolved", path)
	}
}

func paramTypeForStore(schemaType string) string {
	switch schemaType {
	case "integer":
		return store.ParamInteger
	case "number":
		return store.ParamNumber
	case "boolean":
		return store.ParamBoolean
	case "object":
		return store.ParamObject
	case "array":
		return store.ParamArray
	}
	return ""
}

func (a *openAPIConverter) consumes(op map[string]any, path string) string {
	v := a.root["consumes"]
	if value, ok := op["consumes"]; ok {
		v = value
	}
	if v == nil {
		return "application/json"
	}
	values := arr(v, path+".consumes")
	if len(values) == 0 {
		return "application/json"
	}
	if len(values) > 1 {
		a.warn("openapi_selection", path+".consumes")
	}
	return text(values[0], path+".consumes[0]")
}

func (a *openAPIConverter) schemaType(schema map[string]any, path string) string {
	v, ok := schema["type"]
	if !ok {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	if !a.v2 {
		if list, ok := v.([]any); ok {
			if len(list) == 0 {
				fail("invalid_structure", path+".type")
			}
			chosen := ""
			for i, elem := range list {
				t := text(elem, pathIndex(path+".type", i))
				if chosen == "" || (chosen == "null" && t != "null") {
					chosen = t
				}
			}
			return chosen
		}
	}
	return text(v, path+".type")
}

func (a *openAPIConverter) example(value any, schema map[string]any, path string) any {
	s, ok := value.(string)
	if !ok || a.schemaType(schema, path) == "string" {
		return value
	}
	if strings.TrimSpace(s) != "" && json.Valid([]byte(s)) {
		return decodeEmbeddedJSON(s, path)
	}
	return value
}

func (a *openAPIConverter) objectQuery(r *store.Request, param, schema map[string]any, path string) {
	style := str(param, "style", path)
	if style != "" && style != "form" || hasKey(param, "explode") && !boolean(param, "explode", path) || boolean(param, "allowReserved", path) {
		fail("unsupported_parameter", path)
	}
	value, present := param["example"]
	if !present || isBlankValue(value) {
		value, present = schema["example"]
	}
	if !present || isBlankValue(value) {
		value, present = schema["default"]
	}
	if !present || isBlankValue(value) {
		value = a.sample(schema, path+".schema", 0)
		present = false
	}
	value = a.example(value, schema, path)
	fields := obj(value, path)
	for _, key := range sortedKeys(fields) {
		switch fields[key].(type) {
		case map[string]any, []any:
			fail("unsupported_parameter", path)
		}
		r.Params = append(r.Params, store.KV{
			ID:      store.NewID("kv"),
			Key:     key,
			Value:   lexical(fields[key]),
			Enabled: !(!boolean(param, "required", path) && !present),
		})
	}
}

func isBlankValue(v any) bool {
	s, ok := v.(string)
	return ok && s == ""
}

func jsonTextValue(v any, path string) string {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		fail("unsupported_body", path)
	}
	return string(b)
}

func (a *openAPIConverter) requestBody(v any, path string) (store.Body, string) {
	body := a.resolveObject(v, path, false)
	content := obj(body["content"], path+".content")
	keys := sortedKeys(content)
	if len(keys) == 0 {
		fail("unsupported_body", path)
	}
	media := keys[0]
	for _, k := range keys {
		if strings.EqualFold(k, "application/json") {
			media = k
			break
		}
	}
	if len(keys) > 1 {
		a.warn("openapi_selection", path+".content")
	}
	m := obj(content[media], path+".content")
	if nonempty(m["encoding"]) {
		fail("unsupported_body", path+".content.encoding")
	}
	schema := map[string]any{}
	if v, ok := m["schema"]; ok {
		schema = a.resolveObject(v, path+".content.schema", true)
	}
	value, exists := m["example"]
	if !exists && hasKey(m, "examples") {
		examples := obj(m["examples"], path+".content.examples")
		names := sortedKeys(examples)
		if len(names) > 0 {
			example := a.resolveObject(examples[names[0]], path+".content.examples[0]", false)
			if hasKey(example, "externalValue") {
				fail("unsupported_reference", path+".content.examples[0]")
			}
			value, exists = example["value"]
			if len(names) > 1 {
				a.warn("openapi_selection", path+".content.examples")
			}
		}
	}
	if empty, ok := value.(string); ok && empty == "" && a.schemaType(schema, path+".content.schema") != "string" {
		exists = false
	}
	lowerMedia := strings.ToLower(strings.TrimSpace(media))
	if lowerMedia == "application/x-www-form-urlencoded" || lowerMedia == "multipart/form-data" {
		template := map[string]any{}
		if exists {
			template["example"] = value
		}
		return a.formBody(template, schema, lowerMedia, path), ""
	}
	if !exists {
		if len(schema) == 0 && jsonMedia(media) {
			return store.Body{Type: store.BodyNone}, ""
		}
		value = a.sample(schema, path+".content.schema", 0)
	} else if jsonMedia(media) {
		value = a.example(value, schema, path+".content.schema")
	}
	switch {
	case jsonMedia(media):
		return store.Body{Type: store.BodyJSON, Raw: jsonTextValue(value, path+".content")}, media
	case xmlMedia(media):
		return store.Body{Type: store.BodyXML, Raw: lexical(value)}, media
	case htmlMedia(media):
		return store.Body{Type: store.BodyHTML, Raw: lexical(value)}, media
	case strings.HasPrefix(lowerMedia, "text/"), lowerMedia == "application/javascript",
		lowerMedia == "application/ecmascript", lowerMedia == "application/graphql":
		return store.Body{Type: store.BodyText, Raw: lexical(value)}, media
	default:
		fail("unsupported_body", path)
	}
	return store.Body{}, ""
}

func (a *openAPIConverter) formBody(mediaObject, schema map[string]any, media, path string) store.Body {
	out := store.Body{Type: store.BodyForm}
	if media == "multipart/form-data" {
		out.Type = store.BodyMultipart
	}
	fields := map[string]any{}
	example, explicit := mediaObject["example"]
	if !explicit {
		example, explicit = schema["example"]
	}
	if explicit {
		fields = obj(a.example(example, schema, path), path+".content")
	}
	properties := map[string]any{}
	if v, ok := schema["properties"]; ok {
		properties = obj(v, path+".content.schema.properties")
	}
	if !explicit {
		keys := sortedKeys(properties)
		for i, key := range keys {
			p := pathIndex(path+".content.schema.properties", i)
			property := a.resolveObject(properties[key], p, false)
			if boolean(property, "readOnly", p) {
				continue
			}
			if str(property, "format", p) == "binary" {
				value, ok := property["example"]
				if !ok {
					value = ""
				}
				fields[key] = value
			} else {
				fields[key] = a.sample(property, p, 0)
			}
		}
	}
	keys := sortedKeys(fields)
	for i, key := range keys {
		p := pathIndex(path+".content.schema.properties", i)
		property := map[string]any{}
		if v, ok := properties[key]; ok {
			property = a.resolveObject(v, p, false)
		}
		switch fields[key].(type) {
		case []any, map[string]any:
			fail("unsupported_body", p)
		}
		file := str(property, "format", p) == "binary"
		if file && out.Type != store.BodyMultipart {
			fail("unsupported_body", p)
		}
		row := store.KV{ID: store.NewID("kv"), Key: key, Value: lexical(fields[key]), Enabled: true}
		if file {
			row.IsFile = true
			row.Enabled = false
		}
		out.Form = append(out.Form, row)
	}
	return out
}

func (a *openAPIConverter) sample(schema map[string]any, path string, depth int) any {
	if depth > maxDepth {
		fail("limit_exceeded", path)
	}
	if ref, ok := schema["$ref"]; ok {
		key := text(ref, path+".$ref")
		if a.schemas[key] {
			fail("unsupported_reference", path+".$ref")
		}
		a.schemas[key] = true
		defer delete(a.schemas, key)
	}
	schema = a.resolveObject(schema, path, true)
	for _, key := range []string{"example", "default", "const"} {
		if v, ok := schema[key]; ok {
			a.sampleSize(v, path)
			return v
		}
	}
	if v, ok := schema["enum"]; ok {
		values := arr(v, path+".enum")
		if len(values) > 0 {
			a.sampleSize(values[0], path)
			return values[0]
		}
	}
	if nonempty(schema["allOf"]) {
		fail("unsupported_body", path)
	}
	for _, key := range []string{"oneOf", "anyOf"} {
		if v, ok := schema[key]; ok {
			choices := arr(v, path+"."+key)
			if len(choices) == 0 {
				fail("unsupported_body", path)
			}
			a.warn("openapi_schema_choice", path+"."+key)
			childPath := pathIndex(path+"."+key, 0)
			return a.sample(obj(choices[0], childPath), childPath, depth+1)
		}
	}
	typeName := a.schemaType(schema, path)
	if typeName == "" && hasKey(schema, "properties") {
		typeName = "object"
	}
	switch typeName {
	case "object":
		out := map[string]any{}
		if properties, ok := schema["properties"]; ok {
			m := obj(properties, path+".properties")
			keys := sortedKeys(m)
			for i, key := range keys {
				p := pathIndex(path+".properties", i)
				child := a.resolveObject(m[key], p, true)
				if boolean(child, "readOnly", p) {
					continue
				}
				a.row(1, p)
				a.sampleSize(key, p)
				out[key] = a.sample(obj(m[key], p), p, depth+1)
			}
		}
		return out
	case "array":
		return []any{a.sample(obj(schema["items"], path+".items"), path+".items", depth+1)}
	case "integer", "number":
		a.sampleSize(json.Number("0"), path)
		return json.Number("0")
	case "boolean":
		a.sampleSize(false, path)
		return false
	case "null":
		return nil
	case "", "string":
		format := str(schema, "format", path)
		if format == "binary" || format == "byte" {
			fail("unsupported_body", path)
		}
		a.sampleSize("", path)
		return ""
	default:
		fail("unsupported_body", path)
	}
	return nil
}

func (a *openAPIConverter) sampleSize(value any, path string) {
	encoded, err := json.Marshal(value)
	if err != nil {
		fail("unsupported_body", path)
	}
	a.sampleBytes += len(encoded)
	if a.sampleBytes > MaxInputBytes {
		fail("limit_exceeded", path)
	}
}

func (a *openAPIConverter) checkRequest(r *store.Request, path string) {
	a.row(len(r.Params)+len(r.Headers)+len(r.Body.Form), path)
	if r.Body.Type == store.BodyBinary {
		a.warn("local_file_references", path+".body")
	}
	for _, field := range r.Body.Form {
		if field.IsFile {
			a.warn("local_file_references", path+".body")
			break
		}
	}
}
