package api

import (
	"context"
	"errors"
	"io"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/internal/errutil"
	"github.com/mapseekai/ogc-api/internal/jsonutil"
	"github.com/mapseekai/ogc-api/response"
)

// Handle converts an API request to an owned response plan. The host MUST call Finish
// after sending or suppressing the body, including HEAD, 304, cancellation and write errors.
// Context remains live until Finish. A returned Go error means no response could be built.
// Expected client errors become problem responses. Internal errors remain diagnostic only.
func (e *Engine) Handle(parent context.Context, input Input) (plan *response.Plan, resultErr error) {
	if !e.gate.Acquire() {
		e.observe(Event{Stage: "reject", Operation: "admission", Scope: input.Scope, Status: 503, Error: common.ErrUnavailable})
		return e.errorPlan(common.ErrUnavailable, input.Accept)
	}
	ctx, cancel := response.Timeout(parent, e.config.Timeout)
	handedOff := false
	defer func() {
		if !handedOff {
			defer e.gate.Release()
			defer cancel()
			if plan != nil && plan.Body != nil {
				_ = plan.Body.Close()
			}
		}
	}()
	var started time.Time
	if e.config.Observer != nil {
		started = time.Now()
	}
	operation := "request"
	var diagnostic error
	e.observe(Event{Stage: "start", Scope: input.Scope})
	if err := ctx.Err(); err != nil {
		diagnostic = err
	} else {
		plan, operation, diagnostic = e.dispatch(ctx, input)
	}
	if e.config.Observer != nil {
		e.observe(Event{Stage: "business", Operation: operation, Scope: input.Scope, Elapsed: time.Since(started), Error: diagnostic})
	}
	if diagnostic == nil {
		diagnostic = ctx.Err()
	}
	if diagnostic == nil && plan != nil && (input.Method == "GET" || input.Method == "HEAD") && (plan.Status >= 200 && plan.Status < 300 || plan.Status == 304) && e.config.BeforeResponse != nil {
		diagnostic = e.config.BeforeResponse(ctx, input)
		if diagnostic == nil {
			diagnostic = ctx.Err()
		}
	}
	if diagnostic == nil && plan != nil && (input.Method == "GET" || input.Method == "HEAD") {
		diagnostic = response.ApplyConditions(plan, response.Conditions{IfNoneMatch: input.IfNoneMatch, AcceptEncoding: input.AcceptEncoding})
		if diagnostic == nil {
			// Closing discarded content may itself cancel a request or exhaust its deadline.
			diagnostic = ctx.Err()
		}
	}
	if diagnostic != nil {
		if plan != nil {
			discarded := plan
			plan = nil
			diagnostic = errutil.WithCleanup(diagnostic, discarded.Body.Close())
		}
		var err error
		plan, err = e.errorPlan(diagnostic, input.Accept)
		if err != nil {
			return nil, err
		}
		cancel()
		ctx, cancel = response.Timeout(parent, time.Second)
	}
	if plan == nil {
		return nil, errors.New("API operation returned no response")
	}
	if input.Method == "GET" || input.Method == "HEAD" {
		plan.Headers["Vary"] = response.MergeVary(plan.Headers["Vary"], "Accept")
		if operation == "tiles.tile" || operation == "maps.map" {
			plan.Headers["Vary"] = response.MergeVary(plan.Headers["Vary"], "Accept-Encoding")
		}
	}
	plan.Body = &contextBody{Reader: response.Reader{Context: ctx, Source: plan.Body, Length: plan.Length}, Closer: plan.Body}
	var finished func(int64, error)
	if e.config.Observer != nil {
		finished = func(n int64, err error) {
			e.observe(Event{Stage: "finish", Operation: operation, Scope: input.Scope, Status: plan.Status, Elapsed: time.Since(started), BytesRead: n, Error: errors.Join(diagnostic, err)})
		}
	}
	plan.BindLifetime(func() { defer e.gate.Release(); cancel() }, finished)
	if e.config.Observer != nil {
		e.observe(Event{Stage: "handoff", Operation: operation, Scope: input.Scope, Status: plan.Status, Elapsed: time.Since(started), Error: diagnostic})
	}
	handedOff = true
	return plan, nil
}

func (e *Engine) dispatch(ctx context.Context, input Input) (*response.Plan, string, error) {
	limits := e.config.Limits
	if len(input.EscapedPath) > limits.MaxPathBytes || len(input.RawQuery) > limits.MaxQueryBytes {
		return nil, "request", &common.Error{Status: 414, Code: "RequestTooLarge", Description: "Request URI exceeds the configured limit"}
	}
	if len(input.Accept)+len(input.IfNoneMatch)+len(input.AcceptEncoding)+len(input.ContentType)+len(input.Prefer) > limits.MaxHeaderBytes {
		return nil, "request", &common.Error{Status: 431, Code: "RequestTooLarge", Description: "Request headers exceed the configured limit"}
	}
	var values common.Query
	var queryErr error
	switch {
	case input.DecodedQuery != nil:
		if input.RawQuery != "" {
			return nil, "request", common.Invalid("query")
		}
		values, queryErr = common.QueryFromValues(*input.DecodedQuery, limits.MaxQueryBytes, limits.MaxParameters)
	case input.RawQuery != "":
		values, queryErr = common.ParseQuery(input.RawQuery, limits.MaxQueryBytes, limits.MaxParameters)
	}
	if queryErr != nil {
		return nil, "request", queryErr
	}
	if format, ok := values["f"]; ok && format == "" {
		return nil, "request", common.Invalid("f")
	}
	snapshot, err := e.config.Catalog(ctx, input.Scope)
	if err != nil {
		return nil, "catalog", err
	}
	if snapshot == nil || snapshot.baseURL == "" {
		return nil, "catalog", errors.New("uninitialized API snapshot")
	}
	path, err := localPath(input.EscapedPath, snapshot.basePath)
	if err != nil {
		return nil, "routing", err
	}
	// Decode once per segment. Escaped slashes belong to the ID, never to
	// the route. Dynamic directories take precedence over cached documents.
	parts, err := resourcePath(path)
	if err != nil {
		return nil, "routing", err
	}
	// Reuse an already canonical path. Literal delimiters such as commas
	// are valid on the wire but escaped in the document index.
	if strings.Contains(path, "%") || slices.ContainsFunc(parts, func(part string) bool {
		return url.PathEscape(part) != part
	}) {
		path = canonicalPath(parts)
	}
	if path == "/processes" && len(snapshot.processIDs) > 0 {
		_, limit := values["limit"]
		_, cursor := values["cursor"]
		if len(snapshot.processIDs) > defaultProcessLimit || limit || cursor {
			return e.processList(input, snapshot, values)
		}
	}
	resolved := false
	var documentMedia string
	if paging := snapshot.collectionPaging; paging != nil {
		if path == "/collections" {
			return e.collectionList(ctx, input, snapshot, values)
		}
		if snapshot.resolve != nil && (isCollectionResource(parts) || isCollectionDocument(parts)) {
			if input.Method != "GET" && input.Method != "HEAD" {
				return e.methodPlan(input.Accept, "GET, HEAD", "collection")
			}
			if isCollectionDocument(parts) {
				media := common.JSON
				if len(parts) == 3 && (parts[2] == "queryables" || parts[2] == "schema") {
					media = "application/schema+json"
				}
				documentMedia, err = e.negotiateDocument(input.Accept, values, media)
				if err != nil {
					return nil, "collection", err
				}
			} else if parts[2] == "items" {
				if _, err := e.negotiate(input.Accept, values["f"], []string{common.GeoJSON}); err != nil {
					return nil, "features.items", err
				}
			}
			resolved = true
			snapshot, err = snapshot.resolveCollection(ctx, input.Scope, parts[1], limits.MaxDocumentBytes)
			if err != nil {
				return nil, "collection", err
			}
		} else if paging.Provider != nil && len(parts) == 2 && parts[0] == "collections" {
			return e.collectionDescription(ctx, input, snapshot, parts[1], values)
		}
	}
	if doc, ok := snapshot.documents[path]; ok {
		if resolved {
			doc.etag = scopedETag(input, values, doc.data)
		} else {
			if input.Method != "GET" && input.Method != "HEAD" {
				return e.methodPlan(input.Accept, "GET, HEAD", "metadata")
			}
			documentMedia, err = e.negotiateDocument(input.Accept, values, doc.media)
			if err != nil {
				return nil, "metadata", err
			}
		}
		plan, err := e.metadataResponse(values, snapshot, path, doc, documentMedia)
		return plan, "metadata", err
	}
	switch {
	case path == "/map" && snapshot.portrayal != nil:
		if input.Method != "GET" && input.Method != "HEAD" {
			return e.methodPlan(input.Accept, "GET, HEAD", "maps.map")
		}
		return e.mapResponse(ctx, input, snapshot, "", values)
	case len(parts) == 3 && parts[0] == "processes" && parts[2] == "execution":
		return e.executeProcess(ctx, input, snapshot, parts[1], values)
	case len(parts) == 2 && parts[0] == "processes":
		return nil, "processes.description", processError(404, "no-such-process", "Process is not available")
	case len(parts) > 0 && parts[0] == "jobs":
		return e.jobResponse(ctx, input, snapshot, parts, values)
	case isCollectionResource(parts):
		collection, ok := snapshot.collections[parts[1]]
		if !ok {
			return nil, "collection", common.ErrNotFound
		}
		if input.Method != "GET" && input.Method != "HEAD" {
			if !collection.bound(parts) {
				return nil, "collection", common.ErrNotFound
			}
			return e.methodPlan(input.Accept, "GET, HEAD", "collection")
		}
		switch parts[2] {
		case "map":
			return e.mapResponse(ctx, input, snapshot, parts[1], values)
		case "items":
			if collection.features == nil {
				return nil, "features.items", common.ErrNotFound
			}
			// Dynamic item routes already negotiated GeoJSON before resolving the collection.
			if !resolved {
				if _, err := e.negotiate(input.Accept, values["f"], []string{common.GeoJSON}); err != nil {
					return nil, "features.items", err
				}
			}
			return e.featureResponse(ctx, snapshot, collection, parts, values)
		case "tiles":
			return e.tileResponse(ctx, input, collection, parts, values)
		case "coverage":
			return e.coverageResponse(ctx, input, collection, parts[1], values)
		}
	}
	return nil, "routing", common.ErrNotFound
}

func (c collectionBinding) bound(parts []string) bool {
	switch parts[2] {
	case "items":
		return c.features != nil
	case "coverage":
		return c.coverage != nil
	case "map":
		return c.portrayal != nil
	case "tiles":
		_, ok := c.tiles[parts[3]]
		return ok
	}
	return false
}

func isCollectionDocument(parts []string) bool {
	if len(parts) < 2 || parts[0] != "collections" {
		return false
	}
	switch len(parts) {
	case 2:
		return true
	case 3:
		return parts[2] == "queryables" || parts[2] == "schema" || parts[2] == "tiles"
	case 4:
		return parts[2] == "tiles" || parts[2] == "coverage" && (parts[3] == "domainset" || parts[3] == "rangetype")
	}
	return false
}

// Match the entire dynamic route before checking methods or invoking providers.
func isCollectionResource(parts []string) bool {
	if len(parts) < 3 || parts[0] != "collections" {
		return false
	}
	switch parts[2] {
	case "map", "coverage":
		return len(parts) == 3
	case "items":
		return len(parts) == 3 || len(parts) == 4
	case "tiles":
		return len(parts) == 7
	}
	return false
}

func (e *Engine) negotiateDocument(accept string, values common.Query, media string) (string, error) {
	if err := values.Only("f"); err != nil {
		return "", err
	}
	offered := []string{media}
	if media != common.JSON {
		offered = append(offered, common.JSON)
	}
	return e.negotiate(accept, values["f"], offered)
}

func (e *Engine) metadataResponse(values common.Query, snapshot *Snapshot, path string, doc document, media string) (*response.Plan, error) {
	if path == "/processes" && values["f"] != "" {
		link, err := e.config.Limits.pageLink(snapshot.baseURL+path, "self", common.JSON, url.Values{"f": {values["f"]}})
		if err != nil {
			return nil, err
		}
		data, err := jsonutil.Marshal(processDirectory{
			Processes: snapshot.processSummaries(snapshot.processIDs),
			Links:     []common.Link{link},
		}, e.config.Limits.MaxDocumentBytes)
		if err != nil {
			return nil, err
		}
		doc = jsonDocument(data)
	}
	payload := response.Bytes(media, doc.data)
	payload.Cache.ETag = doc.etag
	payload.Cache.CacheControl = snapshot.metadataCacheControl
	return response.New(200, payload), nil
}

func resourcePath(path string) ([]string, error) {
	if path == "/" || path == "" {
		return nil, nil
	}
	if !strings.HasPrefix(path, "/") || strings.HasSuffix(path, "/") || strings.Count(path, "/") > 8 {
		return nil, common.ErrNotFound
	}
	parts := strings.Split(path[1:], "/")
	for i, part := range parts {
		value, err := url.PathUnescape(part)
		if err != nil || !common.ValidID(value) {
			return nil, common.Invalid("path")
		}
		parts[i] = value
	}
	return parts, nil
}

func localPath(path, prefix string) (string, error) {
	if prefix != "" {
		if path == prefix {
			path = "/"
		} else if strings.HasPrefix(path, prefix+"/") {
			path = strings.TrimPrefix(path, prefix)
		} else {
			return "", common.ErrNotFound
		}
	}
	if path == "" {
		path = "/"
	}
	return path, nil
}

func canonicalPath(parts []string) string {
	if len(parts) == 0 {
		return "/"
	}
	encoded := make([]string, len(parts))
	for i, part := range parts {
		encoded[i] = url.PathEscape(part)
	}
	return "/" + strings.Join(encoded, "/")
}

func (e *Engine) negotiate(accept, format string, offered []string) (string, error) {
	if e.config.RequireAccept {
		return common.NegotiateIntersection(accept, format, offered)
	}
	return common.Negotiate(accept, format, offered)
}

func (e *Engine) errorPlan(err error, accept string) (*response.Plan, error) {
	public := common.PublicError(err)
	problem := public.Problem()
	if customize := e.config.CustomizeProblem; customize != nil {
		candidate := customize(problem)
		if candidate.Status >= 400 && candidate.Status <= 599 && candidate.Title != "" && candidate.Type != "" && jsonutil.CheckSize(candidate, 64<<10) == nil {
			problem = candidate
		}
	}
	data, encodeErr := jsonutil.Marshal(problem, 64<<10)
	if encodeErr != nil {
		return nil, encodeErr
	}
	media, negotiationErr := common.Negotiate(accept, "", []string{common.ProblemJSON, common.JSON})
	if negotiationErr != nil || e.config.CustomizeProblem != nil {
		media = common.ProblemJSON
	}
	plan := response.New(problem.Status, response.Bytes(media, data))
	plan.Headers["Vary"] = "Accept"
	plan.ProtocolError = err
	if problem.Status == 503 {
		plan.Headers["Retry-After"] = "1"
	}
	return plan, nil
}

func (e *Engine) methodPlan(accept, allow, operation string) (*response.Plan, string, error) {
	plan, err := e.errorPlan(&common.Error{Status: 405, Code: "MethodNotAllowed", Description: "Method is not available"}, accept)
	if err != nil {
		return nil, operation, err
	}
	plan.Headers["Allow"] = allow
	return plan, operation, nil
}

func payloadPlan(payload response.Payload, expected string) (*response.Plan, error) {
	if err := payload.Validate(expected); err != nil {
		return nil, errutil.WithCleanup(err, payload.Close())
	}
	return response.New(200, payload), nil
}

func (e *Engine) observe(event Event) {
	if e.config.Observer != nil {
		e.config.Observer(event)
	}
}

type contextBody struct {
	response.Reader
	io.Closer
}

func invalidProviderResult(cause error) error {
	// These are provider-output failures, not invalid URL parameters. Preserve
	// the diagnostic chain but do not expose its nested client-error category.
	return &common.Error{Status: 500, Code: "NoApplicableCode", Description: "Internal Server Error", Cause: cause}
}

// pageLink checks the final query against the same limits as incoming requests.
// All parameters are single-valued. Only cursors can come directly from a provider.
func (l Limits) pageLink(base, rel, media string, params url.Values) (common.Link, error) {
	if len(params) > l.MaxParameters || len(params.Get("cursor")) > l.MaxQueryBytes {
		return common.Link{}, errors.New("page link exceeds query limits")
	}
	if !utf8.ValidString(params.Get("cursor")) {
		return common.Link{}, errors.New("invalid provider cursor")
	}
	query := params.Encode()
	if len(query) > l.MaxQueryBytes {
		return common.Link{}, errors.New("page link exceeds query limits")
	}
	if query != "" {
		base += "?" + query
	}
	return common.Link{Href: base, Rel: rel, Type: media}, nil
}
