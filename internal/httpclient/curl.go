package httpclient

import (
	"encoding/base64"
	"errors"
	"net/url"
	"runtime"
	"sort"
	"strings"

	"toolpocket/internal/store"
)

// ParseCurl parses a cURL command line into a request. It understands the
// common flags: -X, -H, -d/--data*/--data-urlencode, -F, -u, -G, -I, --json,
// -A, -e, -b, --url, and ignores flags that do not affect the request.
func ParseCurl(command string) (store.Request, error) {
	req := store.Request{Method: "GET", Body: store.Body{Type: store.BodyNone}, Auth: store.Auth{Type: store.AuthInherit}}
	tokens, err := shellSplit(command)
	if err != nil {
		return req, err
	}
	if len(tokens) == 0 || !strings.EqualFold(tokens[0], "curl") && !strings.EqualFold(tokens[0], "curl.exe") {
		return req, errors.New("不是 cURL 命令（需要以 curl 开头）")
	}

	var (
		method     string
		rawURL     string
		headers    []store.KV
		data       []string
		urlEncoded []string
		forms      []string
		jsonBody   string
		hasJSON    bool
		user       string
		useGet     bool
		headOnly   bool
	)
	argFlags := map[string]bool{
		"-X": true, "--request": true, "-H": true, "--header": true,
		"-d": true, "--data": true, "--data-raw": true, "--data-binary": true, "--data-ascii": true,
		"--data-urlencode": true, "-F": true, "--form": true, "--form-string": true,
		"-u": true, "--user": true, "--url": true, "-A": true, "--user-agent": true,
		"-e": true, "--referer": true, "-b": true, "--cookie": true, "--json": true,
		"-m": true, "--max-time": true, "--connect-timeout": true, "-o": true, "--output": true,
		"--resolve": true, "--cacert": true, "--cert": true, "--key": true, "-w": true, "--write-out": true,
	}
	addHeader := func(line string) {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			// cURL's "Key;" form sends a header with an empty value.
			key = strings.TrimSpace(line)
			if key == "" || !strings.HasSuffix(key, ";") {
				return
			}
			key = strings.TrimSpace(strings.TrimSuffix(key, ";"))
			if key == "" {
				return
			}
			headers = append(headers, store.KV{ID: store.NewID("kv"), Key: key, Enabled: true})
			return
		}
		key = strings.TrimSpace(key)
		if key == "" {
			return
		}
		headers = append(headers, store.KV{ID: store.NewID("kv"), Key: key, Value: strings.TrimSpace(value), Enabled: true})
	}
	for i := 1; i < len(tokens); i++ {
		tok := tokens[i]
		if tok == "--" {
			if i+1 < len(tokens) && rawURL == "" {
				rawURL = tokens[i+1]
			}
			break
		}
		if !strings.HasPrefix(tok, "-") || tok == "-" {
			if rawURL == "" {
				rawURL = tok
			}
			continue
		}
		// Support --flag=value and -Xvalue forms.
		name, inline, hasInline := tok, "", false
		if eq := strings.IndexByte(tok, '='); strings.HasPrefix(tok, "--") && eq > 0 {
			name, inline, hasInline = tok[:eq], tok[eq+1:], true
		}
		if !strings.HasPrefix(name, "--") && len(name) > 2 && argFlags[name[:2]] {
			name, inline, hasInline = name[:2], name[2:], true
		}
		next := func() string {
			if hasInline {
				hasInline = false
				return inline
			}
			if i+1 < len(tokens) {
				i++
				return tokens[i]
			}
			return ""
		}
		switch name {
		case "-X", "--request":
			method = strings.ToUpper(strings.TrimSpace(next()))
		case "-H", "--header":
			addHeader(next())
		case "-d", "--data", "--data-raw", "--data-binary", "--data-ascii":
			data = append(data, next())
		case "--data-urlencode":
			urlEncoded = append(urlEncoded, next())
		case "-F", "--form", "--form-string":
			forms = append(forms, next())
		case "--json":
			jsonBody = next()
			hasJSON = true
		case "-u", "--user":
			user = next()
		case "--url":
			rawURL = next()
		case "-A", "--user-agent":
			addHeader("User-Agent: " + next())
		case "-e", "--referer":
			addHeader("Referer: " + next())
		case "-b", "--cookie":
			addHeader("Cookie: " + next())
		case "-G", "--get":
			useGet = true
		case "-I", "--head":
			headOnly = true
		case "-m", "--max-time", "--connect-timeout", "-o", "--output", "--resolve", "--cacert", "--cert", "--key", "-w", "--write-out":
			_ = next()
		default:
			if argFlags[name] {
				_ = next()
			}
			// Combined short flags such as -sSL: nothing to record.
		}
	}
	if strings.TrimSpace(rawURL) == "" {
		return req, errors.New("cURL 命令里没有 URL")
	}
	req.URL = rawURL

	// Query data for -G goes into the URL.
	if useGet && (len(data) > 0 || len(urlEncoded) > 0) {
		payload := strings.Join(append(append([]string{}, data...), encodedPairs(urlEncoded)...), "&")
		if payload != "" {
			if strings.Contains(req.URL, "?") {
				req.URL += "&" + payload
			} else {
				req.URL += "?" + payload
			}
		}
	}

	contentType := ""
	for _, h := range headers {
		if strings.EqualFold(h.Key, "Content-Type") {
			contentType = h.Value
		}
	}

	switch {
	case len(forms) > 0:
		req.Body.Type = store.BodyMultipart
		for _, f := range forms {
			key, value, ok := strings.Cut(f, "=")
			if !ok || key == "" {
				continue
			}
			kv := store.KV{ID: store.NewID("kv"), Key: key, Enabled: true}
			if strings.HasPrefix(value, "@") || strings.HasPrefix(value, "<") {
				kv.IsFile = true
				file := value[1:]
				if semi := strings.IndexByte(file, ';'); semi >= 0 {
					file = file[:semi]
				}
				kv.Value = file
			} else {
				kv.Value = value
			}
			req.Body.Form = append(req.Body.Form, kv)
		}
	case !useGet && (len(data) > 0 || len(urlEncoded) > 0 || hasJSON):
		raw := jsonBody
		if !hasJSON {
			raw = strings.Join(data, "&")
		}
		if len(urlEncoded) > 0 && !hasJSON {
			if raw != "" {
				raw += "&"
			}
			raw += strings.Join(encodedPairs(urlEncoded), "&")
		}
		lowerCT := strings.ToLower(contentType)
		switch {
		case hasJSON || strings.Contains(lowerCT, "json"):
			req.Body.Type = store.BodyJSON
			req.Body.Raw = raw
			if hasJSON && contentType == "" {
				headers = append(headers, store.KV{ID: store.NewID("kv"), Key: "Content-Type", Value: "application/json", Enabled: true})
			}
		case strings.Contains(lowerCT, "xml"):
			req.Body.Type = store.BodyXML
			req.Body.Raw = raw
		case strings.Contains(lowerCT, "html"):
			req.Body.Type = store.BodyHTML
			req.Body.Raw = raw
		case strings.Contains(lowerCT, "x-www-form-urlencoded") || looksLikeForm(raw):
			req.Body.Type = store.BodyForm
			for _, kv := range parseFormBody(raw) {
				req.Body.Form = append(req.Body.Form, kv)
			}
		default:
			req.Body.Type = store.BodyText
			req.Body.Raw = raw
		}
	}

	req.Headers = headers
	if user != "" && !hasAuthHeader(headers) {
		name, password, _ := strings.Cut(user, ":")
		req.Auth.Type = store.AuthBasic
		req.Auth.Username = name
		req.Auth.Password = password
	}
	if useGet && len(forms) == 0 && len(data) == 0 && !hasJSON && len(urlEncoded) == 0 {
		method = "GET"
	}
	switch {
	case method != "":
		req.Method = method
	case headOnly:
		req.Method = "HEAD"
	case req.Body.Type != store.BodyNone && req.Body.Type != "":
		req.Method = "POST"
	case useGet:
		req.Method = "GET"
	default:
		req.Method = "GET"
	}
	if req.Method == "HEAD" {
		headOnly = true
	}
	store.ParseURLIntoParams(&req)
	store.ParseURLIntoPathParams(&req)
	return req, nil
}

func encodedPairs(items []string) []string {
	var out []string
	for _, item := range items {
		if key, value, ok := strings.Cut(item, "="); ok {
			out = append(out, url.QueryEscape(key)+"="+url.QueryEscape(value))
		} else if item != "" {
			out = append(out, url.QueryEscape(item))
		}
	}
	return out
}

func looksLikeForm(raw string) bool {
	if raw == "" || strings.ContainsAny(raw, "\n\r") {
		return false
	}
	for _, part := range strings.Split(raw, "&") {
		if !strings.Contains(part, "=") {
			return false
		}
	}
	return true
}

func parseFormBody(raw string) []store.KV {
	var out []store.KV
	for _, part := range strings.Split(raw, "&") {
		if part == "" {
			continue
		}
		key, value, _ := strings.Cut(part, "=")
		k, err := url.QueryUnescape(key)
		if err != nil {
			k = key
		}
		v, err := url.QueryUnescape(value)
		if err != nil {
			v = value
		}
		out = append(out, store.KV{ID: store.NewID("kv"), Key: k, Value: v, Enabled: true})
	}
	return out
}

func hasAuthHeader(headers []store.KV) bool {
	for _, h := range headers {
		if strings.EqualFold(h.Key, "Authorization") {
			return true
		}
	}
	return false
}

// ExportCurl renders a request as a cURL command. When resolver is non-nil,
// variables are resolved in the output.
func ExportCurl(req store.Request, resolver *Resolver) string {
	if resolver != nil {
		req = resolver.ResolveRequest(req)
	}
	target, err := normalizeURL(req.URL)
	if err != nil || target == "" {
		target = req.URL
	}
	method := methodOf(req.Method)
	headers := make([][2]string, 0, len(req.Headers)+2)
	hasContentType := false
	for _, kv := range req.Headers {
		if !kv.Enabled || kv.Key == "" {
			continue
		}
		if strings.EqualFold(kv.Key, "Content-Type") {
			hasContentType = true
		}
		headers = append(headers, [2]string{kv.Key, kv.Value})
	}
	switch req.Auth.Type {
	case store.AuthBearer:
		headers = append(headers, [2]string{"Authorization", "Bearer " + req.Auth.Token})
	case store.AuthBasic:
		headers = append(headers, [2]string{"Authorization", "Basic " + basicToken(req.Auth.Username, req.Auth.Password)})
	case store.AuthAPIKey:
		if req.Auth.Key != "" {
			if req.Auth.In == "query" {
				if u, err := url.Parse(target); err == nil {
					q := u.Query()
					q.Set(req.Auth.Key, req.Auth.Value)
					u.RawQuery = q.Encode()
					target = u.String()
				}
			} else {
				headers = append(headers, [2]string{req.Auth.Key, req.Auth.Value})
			}
		}
	}

	var bodyArgs [][2]string
	bodyType := req.Body.Type
	if bodyType != store.BodyNone && bodyType != "" {
		switch bodyType {
		case store.BodyForm:
			values := url.Values{}
			for _, kv := range req.Body.Form {
				if kv.Enabled && kv.Key != "" {
					values.Add(kv.Key, kv.Value)
				}
			}
			if !hasContentType {
				headers = append(headers, [2]string{"Content-Type", "application/x-www-form-urlencoded"})
			}
			if encoded := values.Encode(); encoded != "" {
				bodyArgs = append(bodyArgs, [2]string{"--data-raw", encoded})
			}
		case store.BodyMultipart:
			for _, kv := range req.Body.Form {
				if !kv.Enabled || kv.Key == "" {
					continue
				}
				if kv.IsFile {
					bodyArgs = append(bodyArgs, [2]string{"--form", kv.Key + "=@" + kv.Value})
				} else {
					bodyArgs = append(bodyArgs, [2]string{"--form-string", kv.Key + "=" + kv.Value})
				}
			}
		case store.BodyGraphQL:
			if !hasContentType {
				headers = append(headers, [2]string{"Content-Type", "application/json"})
			}
			if payload, err := GraphQLPayload(req.Body.Query, req.Body.Variables); err == nil {
				bodyArgs = append(bodyArgs, [2]string{"--data-raw", string(payload)})
			}
		case store.BodyBinary:
			if req.Body.File != "" {
				bodyArgs = append(bodyArgs, [2]string{"--data-binary", "@" + req.Body.File})
			}
		default:
			if !hasContentType {
				headers = append(headers, [2]string{"Content-Type", rawContentType(bodyType)})
			}
			raw := req.Body.Raw
			if bodyType == store.BodyJSON {
				raw = store.FilterJSONBody(raw, req.Body.DisabledJSON)
			}
			if raw != "" {
				bodyArgs = append(bodyArgs, [2]string{"--data-raw", raw})
			}
		}
	}
	sortHeaderPairs(headers)

	return formatCurl(runtime.GOOS, method, target, headers, bodyArgs)
}

// sortHeaderPairs orders headers by name, then value, as Reva's generated
// cURL does, so the same request always prints the same command.
func sortHeaderPairs(headers [][2]string) {
	sort.SliceStable(headers, func(i, j int) bool {
		a, b := strings.ToLower(headers[i][0]), strings.ToLower(headers[j][0])
		if a != b {
			return a < b
		}
		return headers[i][1] < headers[j][1]
	})
}

func formatCurl(goos, method, target string, headers, body [][2]string) string {
	program, continuation, quote := "curl", " \\\n  ", shellQuote
	if goos == "windows" {
		program, continuation = "curl.exe", " `\n  "
		quote = func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	}
	var b strings.Builder
	b.WriteString(program + " -X " + method + " " + quote(target))
	for _, h := range headers {
		line := h[0] + ": " + h[1]
		if h[1] == "" {
			line = h[0] + ";"
		}
		b.WriteString(continuation + "-H " + quote(line))
	}
	for _, arg := range body {
		b.WriteString(continuation + arg[0] + " " + quote(arg[1]))
	}
	return b.String()
}

func basicToken(user, pass string) string {
	return base64.StdEncoding.EncodeToString([]byte(user + ":" + pass))
}

// shellQuote quotes a POSIX shell argument using Reva's style: a single quote
// inside the text is written as '"'"' so the command stays readable.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

// shellSplit splits a shell command into words, honoring single quotes,
// double quotes, backslash escapes and line continuations.
func shellSplit(input string) ([]string, error) {
	var (
		tokens  []string
		cur     strings.Builder
		inToken bool
	)
	powershell := strings.HasPrefix(strings.ToLower(strings.TrimSpace(input)), "curl.exe")
	runes := []rune(input)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		switch c {
		case ' ', '\t', '\r':
			if inToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inToken = false
			}
		case '\n':
			if inToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inToken = false
			}
		case '`':
			if powershell && i+1 < len(runes) {
				if runes[i+1] == '\r' && i+2 < len(runes) && runes[i+2] == '\n' {
					i++
				}
				if runes[i+1] == '\n' {
					i++
					continue
				}
			}
			inToken = true
			cur.WriteRune(c)
		case '\\':
			if i+1 < len(runes) {
				if runes[i+1] == '\n' || (runes[i+1] == '\r' && i+2 < len(runes) && runes[i+2] == '\n') {
					// Line continuation.
					if runes[i+1] == '\r' {
						i++
					}
					i++
					continue
				}
				inToken = true
				cur.WriteRune(runes[i+1])
				i++
			}
		case '\'':
			inToken = true
			i++
			for ; i < len(runes); i++ {
				if runes[i] == '\'' {
					if powershell && i+1 < len(runes) && runes[i+1] == '\'' {
						cur.WriteRune('\'')
						i++
						continue
					}
					break
				}
				cur.WriteRune(runes[i])
			}
			if i >= len(runes) {
				return nil, errors.New("cURL 命令里有未闭合的单引号")
			}
		case '"':
			inToken = true
			i++
			closed := false
			for ; i < len(runes); i++ {
				if runes[i] == '\\' && i+1 < len(runes) {
					next := runes[i+1]
					if next == '"' || next == '\\' || next == '$' || next == '`' || next == '\n' {
						if next != '\n' {
							cur.WriteRune(next)
						}
						i++
						continue
					}
				}
				if runes[i] == '"' {
					closed = true
					break
				}
				cur.WriteRune(runes[i])
			}
			if !closed {
				return nil, errors.New("cURL 命令里有未闭合的双引号")
			}
		default:
			inToken = true
			cur.WriteRune(c)
		}
	}
	if inToken {
		tokens = append(tokens, cur.String())
	}
	return tokens, nil
}
