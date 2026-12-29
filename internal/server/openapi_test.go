package server

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

// openAPIMethods are the path-item keys that name an HTTP operation in an
// OpenAPI document; other keys (parameters, summary, ...) are ignored.
var openAPIMethods = map[string]bool{
	"get": true, "put": true, "post": true, "delete": true,
	"options": true, "head": true, "patch": true, "trace": true,
}

var ginParamRegexp = regexp.MustCompile(`:([A-Za-z0-9_]+)`)

// ginPathToOpenAPI converts a Gin route path ("/restaurant/:id") to the
// OpenAPI path templating style ("/restaurant/{id}").
func ginPathToOpenAPI(ginPath string) string {
	return ginParamRegexp.ReplaceAllString(ginPath, "{$1}")
}

// readOpenAPISpec loads the specification from the repository root.
func readOpenAPISpec(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "openapi.yaml"))
	require.NoError(t, err, "openapi.yaml not found at the repository root")
	return data
}

// TestOpenAPISpecMatchesRoutes keeps openapi.yaml honest: every route the
// router serves must be documented, and the spec must not document routes the
// router does not serve. When this test fails, update ../../openapi.yaml in
// the same change as the route modification.
func TestOpenAPISpecMatchesRoutes(t *testing.T) {
	router, _ := newTestRouter(t)

	var spec struct {
		OpenAPI string `yaml:"openapi"`
		Info    struct {
			Title   string `yaml:"title"`
			Version string `yaml:"version"`
		} `yaml:"info"`
		Paths map[string]map[string]any `yaml:"paths"`
	}
	require.NoError(t, yaml.Unmarshal(readOpenAPISpec(t), &spec), "openapi.yaml is not valid YAML")
	require.NotEmpty(t, spec.OpenAPI, "openapi.yaml is missing the openapi version")
	require.NotEmpty(t, spec.Info.Title, "openapi.yaml is missing info.title")
	require.NotEmpty(t, spec.Info.Version, "openapi.yaml is missing info.version")

	specOperations := make(map[string]bool)
	for path, item := range spec.Paths {
		require.True(t, strings.HasPrefix(path, "/"), "openapi.yaml path %q must start with /", path)
		require.NotEmpty(t, item, "openapi.yaml path %q has no operations", path)
		for key := range item {
			method := strings.ToLower(key)
			if openAPIMethods[method] {
				specOperations[strings.ToUpper(method)+" "+path] = true
			}
		}
	}
	require.NotEmpty(t, specOperations, "openapi.yaml documents no operations")

	routerOperations := make(map[string]bool)
	for _, route := range router.Routes() {
		routerOperations[route.Method+" "+ginPathToOpenAPI(route.Path)] = true
	}

	for operation := range routerOperations {
		require.Contains(t, specOperations, operation,
			"router serves %s but openapi.yaml does not document it; update openapi.yaml", operation)
	}
	for operation := range specOperations {
		require.Contains(t, routerOperations, operation,
			"openapi.yaml documents %s but the router does not serve it; update openapi.yaml", operation)
	}
}

// contentTypesOf returns the media types declared by an operation's request
// body in a parsed OpenAPI document.
func contentTypesOf(t *testing.T, operation any) []string {
	t.Helper()
	requestBody, ok := operation.(map[string]any)["requestBody"].(map[string]any)
	require.True(t, ok, "operation must declare a requestBody")
	content, ok := requestBody["content"].(map[string]any)
	require.True(t, ok, "requestBody must declare content")
	types := make([]string, 0, len(content))
	for mediaType := range content {
		types = append(types, mediaType)
	}
	return types
}

// TestOpenAPIMutationOperationsDeclareRequestBodies guards the contract the
// UI depends on: create and update must keep advertising both JSON and form
// request bodies in the spec.
func TestOpenAPIMutationOperationsDeclareRequestBodies(t *testing.T) {
	var spec struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	require.NoError(t, yaml.Unmarshal(readOpenAPISpec(t), &spec))

	for _, target := range []struct {
		path      string
		methodKey string
	}{
		{"/api/v1/restaurant/create", "post"},
		{"/api/v1/restaurant/update/{id}", "patch"},
	} {
		operation, ok := spec.Paths[target.path][target.methodKey]
		require.True(t, ok, "openapi.yaml is missing %s %s", strings.ToUpper(target.methodKey), target.path)
		types := contentTypesOf(t, operation)
		require.Contains(t, types, "application/json", "%s must accept JSON", target.path)
		require.Contains(t, types, "application/x-www-form-urlencoded", "%s must accept form encoding", target.path)
	}
}
