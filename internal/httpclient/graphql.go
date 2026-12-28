package httpclient

import (
	"encoding/json"
	"errors"
	"strings"
)

// GraphQLPayload builds the JSON body for a GraphQL request: the query plus
// the optional variables object.
func GraphQLPayload(query, variables string) ([]byte, error) {
	if strings.TrimSpace(query) == "" {
		return nil, errors.New("请填写 GraphQL Query")
	}
	if strings.TrimSpace(variables) == "" {
		return json.Marshal(map[string]any{"query": query})
	}
	var vars any
	if err := json.Unmarshal([]byte(variables), &vars); err != nil {
		return nil, errors.New("GraphQL Variables 不是有效的 JSON")
	}
	return json.Marshal(map[string]any{"query": query, "variables": vars})
}

// GraphQLIntrospectionQuery asks for the schema types and fields.
const GraphQLIntrospectionQuery = `query IntrospectionQuery {
  __schema {
    queryType { name }
    mutationType { name }
    subscriptionType { name }
    types {
      name
      kind
      fields {
        name
        description
        args { name type { kind name ofType { kind name ofType { kind name } } } }
        type { kind name ofType { kind name ofType { kind name } } }
      }
    }
  }
}`
