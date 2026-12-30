package importer

import (
	"mime"
	"strings"

	"toolpocket/internal/store"
)

func convertHAR(root map[string]any, ctx *parseCtx) (store.Module, []Warning) {
	log := obj(root["log"], "$.log")
	if str(log, "version", "$.log") != "1.2" {
		fail("unsupported_version", "$.log.version")
	}
	entries := arr(log["entries"], "$.log.entries")
	mod := store.Module{
		ID:   store.NewID("mod"),
		Name: "HAR",
		Auth: store.Auth{Type: store.AuthNone},
	}
	// HAR is request extraction; response, page, cache and timing state never
	// becomes history or a saved sample.
	ctx.warn("har_response_omitted", "$.log")

	for i, value := range entries {
		p := pathIndex("$.log.entries", i)
		ctx.node(0, p)
		entry := obj(value, p)
		q := p + ".request"
		r := obj(entry["request"], q)

		method := strings.ToUpper(text(r["method"], q+".method"))
		if !validMethod(method) {
			fail("invalid_structure", q+".method")
		}
		rawURL := text(r["url"], q+".url")
		if strings.TrimSpace(rawURL) == "" {
			fail("invalid_structure", q+".url")
		}

		req := store.Request{
			Method: method,
			URL:    rawURL,
			Body:   store.Body{Type: store.BodyNone},
			Auth:   store.Auth{Type: store.AuthNone},
		}
		for _, k := range []string{"_encoding", "encoding", "_body", "_postData", "body"} {
			if nonempty(r[k]) {
				fail("unsupported_body", q)
			}
		}

		headersVal, hasHeaders := r["headers"]
		if !hasHeaders {
			fail("invalid_structure", q+".headers")
		}
		req.Headers = harHeaderRows(headersVal, q+".headers", ctx)

		if v, ok := r["queryString"]; ok {
			rows := harKV(v, q+".queryString", ctx)
			address, rawQuery, fragment := splitURLRaw(rawURL)
			if !sameQueryRows(parseQueryPairs(rawQuery), rows) {
				query := encodeQueryRows(rows)
				if query != "" {
					req.URL = address + "?" + query + fragment
				} else {
					req.URL = address + fragment
				}
			}
			req.Params = rows
		} else {
			req.URL = rawURL
			store.ParseURLIntoParams(&req)
			store.ParseURLIntoPathParams(&req)
			ctx.row(len(req.Params), q+".queryString")
		}
		if len(req.PathParams) == 0 {
			store.ParseURLIntoPathParams(&req)
		}

		if v, ok := r["cookies"]; ok {
			cookies := arr(v, q+".cookies")
			ctx.row(len(cookies), q+".cookies")
			for j, item := range cookies {
				cookiePath := pathIndex(q+".cookies", j)
				cookie := obj(item, cookiePath)
				_ = text(cookie["name"], cookiePath+".name")
				_ = text(cookie["value"], cookiePath+".value")
			}
			hasCookieHeader := false
			for _, h := range req.Headers {
				if strings.EqualFold(h.Key, "Cookie") {
					hasCookieHeader = true
					break
				}
			}
			if len(cookies) > 0 && !hasCookieHeader {
				ctx.warn("har_cookies_omitted", q+".cookies")
			}
		}

		if v, ok := r["postData"]; ok {
			body, contentType, hasContentType := harBody(v, q+".postData", ctx)
			req.Body = body
			if hasContentType {
				addContentTypeIfNeeded(&req, contentType)
			}
		}

		reqName := method + " " + rawURL
		mod.Items = append(mod.Items, store.Item{
			Kind:    store.KindRequest,
			ID:      store.NewID("req"),
			Name:    reqName,
			Request: &req,
		})
	}
	return mod, nil
}

func harHeaderRows(v any, path string, ctx *parseCtx) []store.KV {
	items := arr(v, path)
	ctx.row(len(items), path)
	out := make([]store.KV, 0, len(items))
	for i, item := range items {
		p := pathIndex(path, i)
		m := obj(item, p)
		key := text(m["name"], p+".name")
		value := text(m["value"], p+".value")
		out = append(out, store.KV{ID: store.NewID("kv"), Key: key, Value: value, Enabled: true})
	}
	return out
}

func harKV(v any, path string, ctx *parseCtx) []store.KV {
	items := arr(v, path)
	ctx.row(len(items), path)
	out := make([]store.KV, 0, len(items))
	for i, item := range items {
		p := pathIndex(path, i)
		m := obj(item, p)
		key := text(m["name"], p+".name")
		value := text(m["value"], p+".value")
		out = append(out, store.KV{ID: store.NewID("kv"), Key: key, Value: value, Enabled: true})
	}
	return out
}

func harBody(v any, path string, ctx *parseCtx) (store.Body, string, bool) {
	m := obj(v, path)
	for key, value := range m {
		if nonempty(value) && key != "mimeType" && key != "params" && key != "text" && key != "comment" {
			fail("unsupported_body", path)
		}
	}
	contentType := text(m["mimeType"], path+".mimeType")
	media, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		fail("unsupported_body", path+".mimeType")
	}
	var params []any
	if value, ok := m["params"]; ok {
		params = arr(value, path+".params")
	}
	textBody, hasText := "", false
	if value, ok := m["text"]; ok {
		textBody = text(value, path+".text")
		hasText = true
	}
	if params != nil && hasText && textBody != "" {
		if media != "application/x-www-form-urlencoded" {
			fail("unsupported_body", path)
		}
		rows := parseQueryPairs(textBody)
		if len(rows) != len(params) {
			fail("unsupported_body", path)
		}
		for i, value := range params {
			item := obj(value, pathIndex(path+".params", i))
			if rows[i].key != str(item, "name", path) || rows[i].value != str(item, "value", path) {
				fail("unsupported_body", path)
			}
		}
	}
	if len(params) > 0 || (!hasText && params != nil) {
		body := store.Body{}
		switch strings.ToLower(media) {
		case "application/x-www-form-urlencoded":
			body.Type = store.BodyForm
		case "multipart/form-data":
			body.Type = store.BodyMultipart
		default:
			fail("unsupported_body", path)
		}
		ctx.row(len(params), path+".params")
		for i, value := range params {
			p := pathIndex(path+".params", i)
			item := obj(value, p)
			for key, val := range item {
				if nonempty(val) && key != "name" && key != "value" && key != "comment" && key != "contentType" {
					fail("unsupported_body", p)
				}
			}
			if _, hasFileName := item["fileName"]; hasFileName {
				fail("unsupported_body", p)
			}
			key := text(item["name"], p+".name")
			val := text(item["value"], p+".value")
			if body.Type == store.BodyMultipart {
				if nonempty(item["contentType"]) || nonempty(item["comment"]) {
					ctx.warn("form_metadata_omitted", p)
				}
				body.Form = append(body.Form, store.KV{ID: store.NewID("kv"), Key: key, Value: val, Enabled: true})
			} else {
				if nonempty(item["contentType"]) {
					fail("unsupported_body", p)
				}
				body.Form = append(body.Form, store.KV{ID: store.NewID("kv"), Key: key, Value: val, Enabled: true})
			}
		}
		return body, "", false
	}
	if !hasText {
		fail("unsupported_body", path)
	}
	lowerMedia := strings.ToLower(media)
	textual := strings.HasPrefix(lowerMedia, "text/") ||
		strings.HasSuffix(lowerMedia, "+json") ||
		strings.HasSuffix(lowerMedia, "+xml")
	switch lowerMedia {
	case "application/json", "application/xml", "application/javascript",
		"application/ecmascript", "application/graphql", "application/x-www-form-urlencoded":
		textual = true
	}
	if !textual || strings.ContainsRune(textBody, '\x00') {
		fail("unsupported_body", path)
	}
	switch {
	case jsonMedia(lowerMedia):
		return store.Body{Type: store.BodyJSON, Raw: textBody}, contentType, true
	case xmlMedia(lowerMedia):
		return store.Body{Type: store.BodyXML, Raw: textBody}, contentType, true
	case htmlMedia(lowerMedia):
		return store.Body{Type: store.BodyHTML, Raw: textBody}, contentType, true
	default:
		return store.Body{Type: store.BodyText, Raw: textBody}, contentType, true
	}
}
