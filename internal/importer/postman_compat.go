package importer

import (
	"strings"

	"toolpocket/internal/store"
)

func validatePostmanSchema(schema string) error {
	if schema == "" {
		return nil
	}
	for _, host := range []string{"https://schema.getpostman.com", "https://schema.postman.com"} {
		for _, version := range []string{"v2.0.0", "v2.1.0"} {
			if schema == host+"/json/collection/"+version+"/collection.json" {
				return nil
			}
		}
	}
	return newParseError("unsupported_version", "$.info.schema")
}

func findPMAuthValue(rows pmAuthValues, key string) (string, bool) {
	for _, row := range rows {
		if strings.EqualFold(row.Key, key) {
			return row.Value, true
		}
	}
	return "", false
}

func convertPMAuth(auth *pmAuth, inherited string) (store.Auth, error) {
	if auth == nil {
		return store.Auth{Type: inherited}, nil
	}
	if auth.Type == "" {
		if len(auth.Bearer) == 0 && len(auth.Basic) == 0 && len(auth.Apikey) == 0 {
			return store.Auth{Type: inherited}, nil
		}
		return store.Auth{}, newParseError("invalid_auth", "$")
	}
	switch auth.Type {
	case "noauth":
		return store.Auth{Type: store.AuthNone}, nil
	case "bearer":
		token, _ := findPMAuthValue(auth.Bearer, "token")
		return store.Auth{Type: store.AuthBearer, Token: token}, nil
	case "basic":
		username, _ := findPMAuthValue(auth.Basic, "username")
		password, _ := findPMAuthValue(auth.Basic, "password")
		return store.Auth{Type: store.AuthBasic, Username: username, Password: password}, nil
	case "apikey":
		key, _ := findPMAuthValue(auth.Apikey, "key")
		value, _ := findPMAuthValue(auth.Apikey, "value")
		placement, _ := findPMAuthValue(auth.Apikey, "in")
		if strings.TrimSpace(key) == "" {
			return store.Auth{}, newParseError("invalid_auth", "$")
		}
		if placement == "" {
			placement = "header"
		}
		if placement != "header" && placement != "query" {
			return store.Auth{}, newParseError("invalid_auth", "$")
		}
		return store.Auth{Type: store.AuthAPIKey, Key: key, Value: value, In: placement}, nil
	default:
		return store.Auth{}, newParseError("unsupported_auth", "$")
	}
}

func convertPostmanDocument(data []byte, root map[string]any, ctx *parseCtx) (store.Module, []Warning) {
	infoVal, ok := root["info"]
	if !ok {
		fail("invalid_structure", "$.info")
	}
	info := obj(infoVal, "$.info")
	if strings.TrimSpace(str(info, "name", "$.info")) == "" {
		fail("invalid_structure", "$.info.name")
	}
	schema := str(info, "schema", "$.info")
	if err := validatePostmanSchema(schema); err != nil {
		if pe, ok := err.(*ParseError); ok {
			fail(pe.Code, pe.Path)
		}
		fail("unsupported_version", "$.info.schema")
	}
	if strings.Contains(schema, "/v2.0.0/") {
		ctx.warn("postman_v20_compatibility", "$.info")
	}
	if v, ok := root["item"]; ok {
		validatePostmanItems(v, "$.item", 0, ctx)
	} else if schema == "" {
		fail("invalid_structure", "$.item")
	}
	if v, ok := root["event"]; ok {
		if events := arr(v, "$.event"); len(events) > 0 {
			ctx.warn("scripts_omitted", "$.event")
		}
	}
	if v, ok := root["variable"]; ok {
		if list, ok := v.([]any); ok && len(list) > 0 {
			ctx.warn("variables_omitted", "$.variable")
		}
	}

	mod, err := ImportPostman(data)
	if err != nil {
		if pe, ok := err.(*ParseError); ok {
			fail(pe.Code, pe.Path)
		}
		fail("invalid_structure", "$")
	}
	return mod, nil
}

func validatePostmanItems(v any, path string, depth int, ctx *parseCtx) {
	for i, value := range arr(v, path) {
		p := pathIndex(path, i)
		ctx.node(depth, p)
		item := obj(value, p)
		children, hasChildren := item["item"]
		request, hasRequest := item["request"]
		if hasChildren && hasRequest {
			fail("invalid_structure", p)
		}
		if hasChildren {
			validatePostmanItems(children, p+".item", depth+1, ctx)
		}
		if hasRequest && request != nil {
			switch request.(type) {
			case string, map[string]any:
			default:
				fail("invalid_structure", p+".request")
			}
		}
	}
}
