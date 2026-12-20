package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"mime"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/internal/jsonutil"
)

var (
	openAPIComponentName = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)
	openAPIResponseCode  = regexp.MustCompile(`^[1-5]([0-9]{2}|XX)$`)
	openAPIHTTPToken     = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")
	openAPIBadEscape     = regexp.MustCompile(`~([^01]|$)`)
)

// OpenAPIDeclaration describes the operations that a host publishes under
// BaseURL. Each operation is explicit. A zero MaxDocumentBytes uses the engine's
// document limit, and a blank Version uses "1.0.0". Schemas adds to the built-in
// OGC API schemas. Security declares alternative sets of required schemes.
type OpenAPIDeclaration struct {
	BaseURL, Title, Description, Version string
	MaxDocumentBytes                     int
	Operations                           []OpenAPIOperation
	Schemas                              map[string]OpenAPISchema
	SecuritySchemes                      map[string]OpenAPISecurityScheme
	Security                             []OpenAPISecurityRequirement
}

// OpenAPIOperation describes an HTTP method and a path relative to BaseURL.
// Every path placeholder occupies a whole segment and has a matching parameter.
// IDs, when supplied, must be unique. A nil Security inherits the document
// security and an empty slice overrides it with no requirements. ConditionalRead
// adds If-None-Match, ETag, and 304 for a GET or HEAD with a 200 response.
type OpenAPIOperation struct {
	Path, Method, ID, Summary, Description string
	Parameters                             []OpenAPIParameter
	Responses                              map[string]OpenAPIResponse
	RequestBody                            *OpenAPIRequestBody
	Security                               []OpenAPISecurityRequirement
	Deprecated, ConditionalRead            bool
}

// OpenAPIParameter declares a path, query, header, or cookie parameter.
// Path parameters are required. Query parameters use form style without
// exploding arrays. A nil Schema uses the string type.
type OpenAPIParameter struct {
	Name, In, Description string
	Required              bool
	Schema                OpenAPISchema
}

// OpenAPISchema contains native JSON values for an OpenAPI 3.0 Schema Object
// or local reference. Valid references point to objects in the resulting document.
type OpenAPISchema map[string]any

// OpenAPIResponse describes a status response. Content maps media types to
// schemas. A nil schema leaves the representation's schema unspecified.
type OpenAPIResponse struct {
	Description string
	Content     map[string]OpenAPISchema
	Headers     map[string]OpenAPIHeader
}

// OpenAPIHeader describes a response header. A nil Schema uses the string type.
type OpenAPIHeader struct {
	Description string
	Schema      OpenAPISchema
}

// OpenAPIRequestBody describes the expected request representations.
type OpenAPIRequestBody struct {
	Description string
	Required    bool
	Content     map[string]OpenAPISchema
}

// OpenAPISecurityScheme describes an HTTP authentication scheme or an API key
// in a header, cookie or query parameter. Only HTTP schemes use Scheme.
type OpenAPISecurityScheme struct {
	Type         string `json:"type"`
	Description  string `json:"description,omitempty"`
	Name         string `json:"name,omitempty"`
	In           string `json:"in,omitempty"`
	Scheme       string `json:"scheme,omitempty"`
	BearerFormat string `json:"bearerFormat,omitempty"`
}

// OpenAPISecurityRequirement lists schemes that a client must use together.
// Use an empty requirement to allow an unauthenticated alternative.
type OpenAPISecurityRequirement []string

// EncodeOpenAPI returns an owned OpenAPI 3.0.3 JSON document for the declaration.
// It performs no I/O and does not bind routes or authorize requests. Inputs must
// remain stable during the call. Only local JSON Pointer references are supported.
func EncodeOpenAPI(declaration OpenAPIDeclaration) ([]byte, error) {
	limit := declaration.MaxDocumentBytes
	if limit == 0 {
		limit = (Limits{}).Defaults().MaxDocumentBytes
	}
	if limit < 1 {
		return nil, jsonutil.ErrTooLarge
	}
	// A declaration repeats the path for up to eight HTTP methods. Bound that
	// input separately from the final document, which stores each path once.
	const methodsPerPath = 8
	inputLimit := min(limit, math.MaxInt/methodsPerPath) * methodsPerPath
	if err := jsonutil.CheckSize(declaration, inputLimit); err != nil {
		return nil, err
	}
	if strings.TrimSpace(declaration.Title) == "" {
		return nil, errors.New("OpenAPI title is required")
	}
	baseURL, err := publicDocumentBaseURL(declaration.BaseURL, limit)
	if err != nil {
		return nil, err
	}
	if declaration.Version == "" {
		declaration.Version = "1.0.0"
	}
	schemas := openSchemas()
	for name, schema := range declaration.Schemas {
		_, exists := schemas[name]
		if exists || !openAPIComponentName.MatchString(name) || schema == nil {
			return nil, fmt.Errorf("invalid or duplicate OpenAPI schema %q", name)
		}
		schemas[name] = schema
	}

	for name, scheme := range declaration.SecuritySchemes {
		if !openAPIComponentName.MatchString(name) || !scheme.valid() {
			return nil, fmt.Errorf("invalid OpenAPI security scheme %q", name)
		}
	}
	security, err := declaredSecurity(declaration.Security, declaration.SecuritySchemes)
	if err != nil {
		return nil, err
	}
	paths := openPaths{}
	shapes, ids := map[string]string{}, map[string]bool{}
	for _, op := range declaration.Operations {
		method := strings.ToLower(op.Method)
		switch method {
		case "get", "head", "post", "put", "patch", "delete", "options", "trace":
		default:
			return nil, fmt.Errorf("invalid OpenAPI method %q", op.Method)
		}
		shape, placeholders, err := declarationPath(op.Path)
		if err != nil {
			return nil, err
		}
		if other, found := shapes[shape]; found && other != op.Path || paths[op.Path][method] != nil {
			return nil, fmt.Errorf("conflicting OpenAPI path %s %s", method, op.Path)
		}
		if op.ID != "" && ids[op.ID] {
			return nil, fmt.Errorf("duplicate OpenAPI operation ID %q", op.ID)
		}
		operation, err := op.document(method, placeholders, declaration.SecuritySchemes)
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", method, op.Path, err)
		}
		if paths[op.Path] == nil {
			paths[op.Path] = map[string]any{}
		}
		paths[op.Path][method], shapes[shape], ids[op.ID] = operation, op.Path, true
	}
	components := map[string]any{"schemas": schemas}
	if len(declaration.SecuritySchemes) > 0 {
		components["securitySchemes"] = declaration.SecuritySchemes
	}
	document := openDocument(declaration.Title, declaration.Description, declaration.Version, baseURL, paths, components)
	if security != nil {
		document["security"] = security
	}
	data, err := jsonutil.Marshal(document, limit)
	if err != nil {
		return nil, err
	}
	if err := checkOpenAPIReferences(data); err != nil {
		return nil, err
	}
	return data, nil
}

func (o OpenAPIOperation) document(method string, placeholders map[string]bool, schemes map[string]OpenAPISecurityScheme) (map[string]any, error) {
	params, err := declaredParameters(o.Parameters, placeholders, o.ConditionalRead)
	if err != nil {
		return nil, err
	}
	responses, err := declaredResponses(o.Responses)
	if err != nil {
		return nil, err
	}
	operation := openOperationFields(o.ID, o.Summary, params, responses)
	if o.Description != "" {
		operation["description"] = o.Description
	}
	if o.Deprecated {
		operation["deprecated"] = true
	}
	security, err := declaredSecurity(o.Security, schemes)
	if err != nil {
		return nil, err
	}
	if security != nil {
		operation["security"] = security
	}
	if o.RequestBody != nil {
		content, err := declaredContent(o.RequestBody.Content)
		if err != nil {
			return nil, err
		}
		if len(content) == 0 {
			return nil, errors.New("OpenAPI request body requires a media type")
		}
		body := map[string]any{"required": o.RequestBody.Required, "content": content}
		if o.RequestBody.Description != "" {
			body["description"] = o.RequestBody.Description
		}
		operation["requestBody"] = body
	}
	if o.ConditionalRead {
		if (method != "get" && method != "head") || responses["200"] == nil || responses["304"] != nil {
			return nil, errors.New("OpenAPI conditional reads require GET or HEAD, a 200 response and no declared 304 response")
		}
		for name := range o.Responses["200"].Headers {
			if strings.EqualFold(name, "ETag") {
				return nil, errors.New("OpenAPI conditional reads already declare ETag")
			}
		}
		addConditionalRead(operation)
	}
	return operation, nil
}

func declarationPath(path string) (string, map[string]bool, error) {
	params := map[string]bool{}
	if path == "/" {
		return path, params, nil
	}
	if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "?#") {
		return "", nil, fmt.Errorf("invalid OpenAPI path %q", path)
	}
	parts := strings.Split(path[1:], "/")
	for i, part := range parts {
		name, template := strings.CutPrefix(part, "{")
		if template {
			name, closed := strings.CutSuffix(name, "}")
			if !closed || !openAPIComponentName.MatchString(name) || params[name] {
				return "", nil, fmt.Errorf("invalid or repeated OpenAPI path placeholder %q", part)
			}
			params[name] = true
			parts[i] = "{}"
			continue
		}
		unescaped, err := url.PathUnescape(part)
		if err != nil || !common.ValidID(unescaped) || strings.ContainsAny(part, "{} ") {
			return "", nil, fmt.Errorf("invalid OpenAPI path segment %q", part)
		}
		parts[i] = url.PathEscape(unescaped)
	}
	return "/" + strings.Join(parts, "/"), params, nil
}

func declaredParameters(parameters []OpenAPIParameter, placeholders map[string]bool, conditional bool) ([]any, error) {
	type parameterKey struct{ in, name string }
	seen := make(map[parameterKey]bool, len(parameters))
	out := make([]any, 0, len(parameters))
	for _, p := range parameters {
		if !common.ValidID(p.Name) {
			return nil, errors.New("invalid OpenAPI parameter name")
		}
		name := p.Name
		var parameter map[string]any
		schema := stringSchema(p.Schema)
		switch p.In {
		case "path":
			if !placeholders[p.Name] {
				return nil, fmt.Errorf("undeclared OpenAPI path placeholder %q", p.Name)
			}
			delete(placeholders, p.Name)
			parameter = pathParameter(p.Name, nil)
			parameter["schema"] = schema
		case "query":
			parameter = queryParameter(p.Name, p.Description, schema)
			parameter["required"] = p.Required
		case "header", "cookie":
			if !openAPIHTTPToken.MatchString(name) {
				return nil, fmt.Errorf("invalid OpenAPI %s parameter %q", p.In, name)
			}
			if p.In == "header" {
				name = strings.ToLower(name)
				switch name {
				case "accept", "content-type", "authorization":
					return nil, fmt.Errorf("reserved OpenAPI header parameter %q", p.Name)
				case "if-none-match":
					if conditional {
						return nil, errors.New("OpenAPI conditional reads already declare If-None-Match")
					}
				}
			}
			parameter = map[string]any{"name": p.Name, "in": p.In, "required": p.Required, "schema": schema}
		default:
			return nil, fmt.Errorf("invalid OpenAPI parameter location %q", p.In)
		}
		key := parameterKey{p.In, name}
		if seen[key] {
			return nil, fmt.Errorf("duplicate OpenAPI %s parameter %q", p.In, p.Name)
		}
		seen[key] = true
		if p.Description != "" {
			parameter["description"] = p.Description
		}
		out = append(out, parameter)
	}
	if len(placeholders) != 0 {
		return nil, errors.New("missing OpenAPI path parameters")
	}
	return out, nil
}

func declaredResponses(responses map[string]OpenAPIResponse) (map[string]any, error) {
	if len(responses) == 0 {
		return nil, errors.New("at least one OpenAPI response is required")
	}
	out := make(map[string]any, len(responses))
	for status, response := range responses {
		if (status != "default" && !openAPIResponseCode.MatchString(status)) || strings.TrimSpace(response.Description) == "" {
			return nil, fmt.Errorf("invalid OpenAPI response %q", status)
		}
		content, err := declaredContent(response.Content)
		if err != nil {
			return nil, err
		}
		encoded := map[string]any{"description": response.Description}
		if len(content) > 0 {
			if status == "204" || status == "304" {
				return nil, fmt.Errorf("OpenAPI response %s cannot carry content", status)
			}
			encoded["content"] = content
		}
		if len(response.Headers) > 0 {
			headers := make(map[string]any, len(response.Headers))
			seen := make(map[string]bool, len(response.Headers))
			for name, header := range response.Headers {
				lower := strings.ToLower(name)
				if !openAPIHTTPToken.MatchString(name) || lower == "content-type" || seen[lower] {
					return nil, fmt.Errorf("invalid or duplicate OpenAPI response header %q", name)
				}
				seen[lower] = true
				value := map[string]any{"schema": stringSchema(header.Schema)}
				if header.Description != "" {
					value["description"] = header.Description
				}
				headers[name] = value
			}
			encoded["headers"] = headers
		}
		out[status] = encoded
	}
	return out, nil
}

func declaredContent(schemas map[string]OpenAPISchema) (map[string]any, error) {
	if len(schemas) == 0 {
		return nil, nil
	}
	content := make(map[string]any, len(schemas))
	for media, schema := range schemas {
		format, _, err := mime.ParseMediaType(media)
		if err != nil || !strings.Contains(format, "/") {
			return nil, fmt.Errorf("invalid OpenAPI media type %q", media)
		}
		value := map[string]any{}
		if schema != nil {
			value["schema"] = schema
		}
		content[media] = value
	}
	return content, nil
}

func stringSchema(schema OpenAPISchema) OpenAPISchema {
	if schema == nil {
		return OpenAPISchema{"type": "string"}
	}
	return schema
}

func (s OpenAPISecurityScheme) valid() bool {
	switch s.Type {
	case "apiKey":
		return (s.In == "header" || s.In == "query" || s.In == "cookie") && openAPIHTTPToken.MatchString(s.Name) &&
			s.Scheme == "" && s.BearerFormat == ""
	case "http":
		return s.Name == "" && s.In == "" && openAPIHTTPToken.MatchString(s.Scheme) &&
			(s.BearerFormat == "" || strings.EqualFold(s.Scheme, "bearer"))
	default:
		return false
	}
}

func declaredSecurity(requirements []OpenAPISecurityRequirement, schemes map[string]OpenAPISecurityScheme) ([]map[string][]string, error) {
	if requirements == nil {
		return nil, nil
	}
	out := make([]map[string][]string, 0, len(requirements))
	for _, requirement := range requirements {
		names := make(map[string][]string, len(requirement))
		for _, name := range requirement {
			_, exists := schemes[name]
			if !exists || names[name] != nil {
				return nil, fmt.Errorf("unknown or duplicate OpenAPI security requirement %q", name)
			}
			names[name] = []string{}
		}
		out = append(out, names)
	}
	return out, nil
}

func checkOpenAPIReferences(data []byte) error {
	var root map[string]any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&root); err != nil {
		return err
	}
	checkContent := func(container map[string]any) error {
		content, _ := container["content"].(map[string]any)
		for _, media := range content {
			if err := checkOpenAPISchema(root, media.(map[string]any)["schema"]); err != nil {
				return err
			}
		}
		headers, _ := container["headers"].(map[string]any)
		for _, header := range headers {
			if err := checkOpenAPISchema(root, header.(map[string]any)["schema"]); err != nil {
				return err
			}
		}
		return nil
	}
	schemas := root["components"].(map[string]any)["schemas"].(map[string]any)
	for _, schema := range schemas {
		if err := checkOpenAPISchema(root, schema); err != nil {
			return err
		}
	}
	for _, path := range root["paths"].(map[string]any) {
		for _, method := range path.(map[string]any) {
			operation := method.(map[string]any)
			for _, parameter := range operation["parameters"].([]any) {
				if err := checkOpenAPISchema(root, parameter.(map[string]any)["schema"]); err != nil {
					return err
				}
			}
			for _, response := range operation["responses"].(map[string]any) {
				if err := checkContent(response.(map[string]any)); err != nil {
					return err
				}
			}
			if body, ok := operation["requestBody"].(map[string]any); ok {
				if err := checkContent(body); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func checkOpenAPISchema(root map[string]any, value any) error {
	schema, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	if raw, found := schema["$ref"]; found {
		ref, _ := raw.(string)
		if !resolveOpenAPIReference(root, ref) {
			return fmt.Errorf("unresolvable OpenAPI reference %q", ref)
		}
	}
	for _, name := range []string{"allOf", "anyOf", "oneOf"} {
		subs, _ := schema[name].([]any)
		for _, sub := range subs {
			if err := checkOpenAPISchema(root, sub); err != nil {
				return err
			}
		}
	}
	for _, name := range []string{"additionalProperties", "items", "not"} {
		if err := checkOpenAPISchema(root, schema[name]); err != nil {
			return err
		}
	}
	properties, _ := schema["properties"].(map[string]any)
	for _, property := range properties {
		if err := checkOpenAPISchema(root, property); err != nil {
			return err
		}
	}
	return nil
}

func resolveOpenAPIReference(root map[string]any, ref string) bool {
	fragment, local := strings.CutPrefix(ref, "#")
	if !local {
		return false
	}
	path, err := url.PathUnescape(fragment)
	if err != nil || !strings.HasPrefix(path, "/") || openAPIBadEscape.MatchString(path) {
		return false
	}
	var value any = root
	for part := range strings.SplitSeq(path[1:], "/") {
		switch next := value.(type) {
		case map[string]any:
			key := strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
			value = next[key]
		case []any:
			index, err := strconv.Atoi(part)
			if err != nil || index < 0 || index >= len(next) || strconv.Itoa(index) != part {
				return false
			}
			value = next[index]
		default:
			return false
		}
	}
	_, found := value.(map[string]any)
	return found
}
