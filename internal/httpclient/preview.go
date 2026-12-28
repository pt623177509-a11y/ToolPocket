package httpclient

import (
	"fmt"
	"net/url"
	"sort"
	"strings"

	"encoding/base64"
	"toolpocket/internal/store"
)

// PreviewRequest builds the concrete request the way Send would, without
// sending it or opening local files. Variable resolution and auth inheritance
// happen before this call, exactly as they do for a real send.
func PreviewRequest(req store.Request, settings store.Settings) (ActualRequest, error) {
	target, err := normalizeURL(req.URL)
	if err != nil {
		return ActualRequest{}, err
	}
	contentType := ""
	body := ""
	bodyFile := ""
	multipart := false
	switch req.Body.Type {
	case store.BodyJSON:
		body = store.FilterJSONBody(req.Body.Raw, req.Body.DisabledJSON)
		contentType = rawContentType(req.Body.Type)
	case store.BodyText, store.BodyXML, store.BodyHTML:
		body = req.Body.Raw
		contentType = rawContentType(req.Body.Type)
	case store.BodyForm:
		values := url.Values{}
		for _, kv := range req.Body.Form {
			if kv.Enabled && kv.Key != "" {
				values.Add(kv.Key, kv.Value)
			}
		}
		body = values.Encode()
		contentType = "application/x-www-form-urlencoded"
	case store.BodyGraphQL:
		payload, err := GraphQLPayload(req.Body.Query, req.Body.Variables)
		if err != nil {
			return ActualRequest{}, err
		}
		body = string(payload)
		contentType = "application/json"
	case store.BodyMultipart:
		multipart = true
		var lines []string
		for _, kv := range req.Body.Form {
			if !kv.Enabled || kv.Key == "" {
				continue
			}
			if kv.IsFile {
				lines = append(lines, kv.Key+": 文件 "+kv.Value)
			} else {
				lines = append(lines, kv.Key+": "+kv.Value)
			}
		}
		body = strings.Join(lines, "\n")
	case store.BodyBinary:
		bodyFile = strings.TrimSpace(req.Body.File)
		contentType = "application/octet-stream"
	}

	// Validate typed headers and parameters the way BuildRequest does.
	for i := range req.Headers {
		kv := &req.Headers[i]
		if !kv.Enabled || kv.Key == "" {
			continue
		}
		canonical, err := store.CanonicalValue(*kv)
		if err != nil {
			return ActualRequest{}, fmt.Errorf("请求头 %s: %v", kv.Key, err)
		}
		kv.Value = canonical
	}
	for i := range req.Params {
		kv := &req.Params[i]
		if !kv.Enabled || kv.Key == "" {
			continue
		}
		if _, err := store.CanonicalValue(*kv); err != nil {
			return ActualRequest{}, fmt.Errorf("参数 %s: %v", kv.Key, err)
		}
	}

	if req.Auth.Type == store.AuthAPIKey && req.Auth.In == "query" && req.Auth.Key != "" {
		u, err := url.Parse(target)
		if err != nil {
			return ActualRequest{}, err
		}
		q := u.Query()
		q.Set(req.Auth.Key, req.Auth.Value)
		u.RawQuery = q.Encode()
		target = u.String()
	}

	type headerEntry struct {
		key    string
		values []string
	}
	headers := map[string]*headerEntry{}
	setHeader := func(key, value string, replace bool) {
		lower := strings.ToLower(key)
		entry := headers[lower]
		if entry == nil {
			entry = &headerEntry{key: key}
			headers[lower] = entry
		}
		if replace {
			entry.values = []string{value}
		} else {
			entry.values = append(entry.values, value)
		}
	}
	for _, kv := range req.Headers {
		if !kv.Enabled || kv.Key == "" {
			continue
		}
		setHeader(kv.Key, kv.Value, false)
	}
	switch req.Auth.Type {
	case store.AuthBearer:
		setHeader("Authorization", "Bearer "+req.Auth.Token, true)
	case store.AuthBasic:
		setHeader("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(req.Auth.Username+":"+req.Auth.Password)), true)
	case store.AuthAPIKey:
		if req.Auth.Key != "" && req.Auth.In != "query" {
			setHeader(req.Auth.Key, req.Auth.Value, true)
		}
	}
	if contentType != "" && headers["content-type"] == nil {
		if multipart {
			setHeader("Content-Type", "multipart/form-data（发送时自动生成边界）", true)
		} else {
			setHeader("Content-Type", contentType, true)
		}
	}
	if settings.UserAgent != "" && headers["user-agent"] == nil {
		setHeader("User-Agent", settings.UserAgent, true)
	}

	keys := make([]string, 0, len(headers))
	for k := range headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	a := ActualRequest{Method: methodOf(req.Method), URL: target, Body: body, BodyFile: bodyFile}
	for _, k := range keys {
		entry := headers[k]
		a.Headers = append(a.Headers, [2]string{entry.key, strings.Join(entry.values, ", ")})
	}
	if len(body) > MaxActualBody {
		a.BodyTruncated = true
		a.Body = body[:MaxActualBody]
	}
	a.Curl = actualCurl(&a, req, multipart)
	return a, nil
}
