package api

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/url"
	"slices"
	"strconv"

	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/internal/errutil"
	"github.com/mapseekai/ogc-api/internal/jsonutil"
	"github.com/mapseekai/ogc-api/internal/prefer"
	"github.com/mapseekai/ogc-api/processes"
	"github.com/mapseekai/ogc-api/response"
)

const defaultProcessLimit = 10

func (e *Engine) processList(input Input, snapshot *Snapshot, values common.Query) (*response.Plan, string, error) {
	const operation = "processes.list"
	if input.Method != "GET" && input.Method != "HEAD" {
		return e.methodPlan(input.Accept, "GET, HEAD", operation)
	}
	if err := values.Only("f", "limit", "cursor"); err != nil {
		return nil, operation, err
	}
	if _, err := e.negotiate(input.Accept, values["f"], []string{common.JSON}); err != nil {
		return nil, operation, err
	}
	limit, err := values.Integer("limit", defaultProcessLimit, 1, 1000)
	if err != nil {
		return nil, operation, err
	}
	start := uint64(0)
	if cursor, ok := values["cursor"]; ok {
		start, err = strconv.ParseUint(cursor, 10, 64)
		if err != nil || start > uint64(len(snapshot.processes)) {
			return nil, operation, common.Invalid("cursor")
		}
	}
	end := min(start+limit, uint64(len(snapshot.processIDs)))
	// Keep the explicit format override when a client follows a link with
	// the same Accept header. Encode the shared fields only once per page.
	suffix := "&limit=" + strconv.FormatUint(limit, 10)
	parameters := 2 // cursor and limit
	if format := values["f"]; format != "" {
		suffix = "&f=" + url.QueryEscape(format) + suffix
		parameters++
	}
	links := make([]common.Link, 0, 2)
	for _, page := range []struct {
		rel      string
		position uint64
	}{{"self", start}, {"next", end}} {
		if page.rel == "next" && end == uint64(len(snapshot.processIDs)) {
			break
		}
		query := "cursor=" + strconv.FormatUint(page.position, 10) + suffix
		if len(query) > e.config.Limits.MaxQueryBytes || parameters > e.config.Limits.MaxParameters {
			return nil, operation, errors.New("process page link exceeds query limits")
		}
		links = append(links, snapshot.link("/processes?"+query, page.rel, common.JSON))
	}
	summaries := snapshot.processSummaries(snapshot.processIDs[start:end])
	// Percent-encoded aliases identify the same page and share a validator.
	input.EscapedPath = snapshot.basePath + "/processes"
	plan, err := e.scopedMetadata(input, values, processDirectory{Processes: summaries, Links: links})
	return plan, operation, err
}

func (e *Engine) executeProcess(ctx context.Context, input Input, snapshot *Snapshot, id string, values common.Query) (*response.Plan, string, error) {
	const operation = "processes.execute"
	service, ok := snapshot.processes[id]
	if !ok {
		return nil, operation, processError(404, "no-such-process", "Process is not available")
	}
	if input.Method != "POST" {
		return e.methodPlan(input.Accept, "POST", operation)
	}
	if err := values.Only(); err != nil {
		return nil, operation, err
	}
	media, _, err := mime.ParseMediaType(input.ContentType)
	if err != nil || media != common.JSON {
		return nil, operation, &common.Error{Status: 415, Code: "UnsupportedMediaType", Description: "Execution requires application/json"}
	}
	request, err := processes.Decode(ctx, input.Body, e.config.Limits.MaxBodyBytes)
	if err != nil {
		return nil, operation, err
	}
	request, err = service.Normalize(request)
	if err != nil {
		return nil, operation, err
	}
	asynchronous, applied := prefer.Execution(input.Prefer, service.Executor != nil, service.Submitter != nil)
	if asynchronous || request.Response == "document" {
		if _, err := common.Negotiate(input.Accept, "", []string{common.JSON}); err != nil {
			return nil, operation, err
		}
	}
	if err := service.Validate(ctx, request); err != nil {
		return nil, operation, err
	}
	if err := ctx.Err(); err != nil {
		return nil, operation, err
	}
	if asynchronous {
		status, err := service.Submitter.Submit(ctx, request)
		if err != nil {
			return nil, operation, err
		}
		if status.ProcessID == "" {
			status.ProcessID = id
		}
		if status.Type == "" {
			status.Type = "process"
		}
		if status.ProcessID != id {
			return nil, operation, fmt.Errorf("job service returned a different process")
		}
		if err := processes.CheckStatus(status); err != nil {
			return nil, operation, err
		}
		status = statusLinks(snapshot, status)
		plan, err := jsonPlan(201, status, e.config.Limits.MaxDocumentBytes)
		if err != nil {
			return nil, operation, err
		}
		plan.Headers["Location"] = snapshot.baseURL + "/jobs/" + url.PathEscape(status.JobID)
		if applied {
			plan.Headers["Preference-Applied"] = "respond-async"
		}
		return plan, operation, nil
	}
	results, err := service.Executor.Execute(ctx, request)
	if err != nil {
		return nil, operation, errutil.WithCleanup(err, results.Close())
	}
	plan, err := e.processResults(ctx, input.Accept, request, results)
	return plan, operation, err
}

func (e *Engine) jobResponse(ctx context.Context, input Input, snapshot *Snapshot, parts []string, values common.Query) (*response.Plan, string, error) {
	const operation = "processes.job"
	if snapshot.jobs == nil || len(parts) > 3 || len(parts) == 3 && parts[2] != "results" {
		return nil, operation, processError(404, "no-such-job", "Job is not available")
	}
	if len(parts) == 1 {
		return e.jobList(ctx, input, snapshot, values)
	}
	allowed := "GET, HEAD"
	if len(parts) == 2 && snapshot.jobs.Dismisser != nil {
		allowed += ", DELETE"
	}
	if input.Method != "GET" && input.Method != "HEAD" && !(input.Method == "DELETE" && len(parts) == 2 && snapshot.jobs.Dismisser != nil) {
		return e.methodPlan(input.Accept, allowed, operation)
	}
	if err := values.Only(); err != nil {
		return nil, operation, err
	}
	status, err := snapshot.jobs.Reader.Status(ctx, parts[1])
	if errors.Is(err, common.ErrNotFound) {
		failure := processError(404, "no-such-job", "Job is not available")
		failure.Cause = err
		return nil, operation, failure
	}
	if err != nil {
		return nil, operation, err
	}
	if err := processes.CheckStatus(status); err != nil {
		return nil, operation, err
	}
	if status.JobID != parts[1] {
		return nil, operation, fmt.Errorf("job reader returned a different job")
	}
	if _, visible := snapshot.processes[status.ProcessID]; !visible {
		return nil, operation, processError(404, "no-such-job", "Job is not available")
	}
	if len(parts) == 2 {
		if _, err := common.Negotiate(input.Accept, "", []string{common.JSON}); err != nil {
			return nil, operation, err
		}
	}
	if input.Method == "DELETE" {
		if err := ctx.Err(); err != nil {
			return nil, operation, err
		}
		processID := status.ProcessID
		status, err = snapshot.jobs.Dismisser.Dismiss(ctx, parts[1])
		if err != nil {
			return nil, operation, err
		}
		if err := processes.CheckStatus(status); err != nil {
			return nil, operation, err
		}
		if status.JobID != parts[1] || status.ProcessID != processID || status.Status != "dismissed" {
			return nil, operation, fmt.Errorf("job service did not return the dismissed job")
		}
	}
	if len(parts) == 2 {
		plan, err := jsonPlan(200, statusLinks(snapshot, status), e.config.Limits.MaxDocumentBytes)
		return plan, operation, err
	}
	if status.Status == "accepted" || status.Status == "running" {
		return nil, operation, processError(404, "result-not-ready", "Job results are not ready")
	}
	if status.Status == "dismissed" {
		return nil, operation, processError(404, "no-such-job", "Job has been dismissed")
	}
	result, err := snapshot.jobs.Reader.Results(ctx, parts[1])
	if err != nil {
		return nil, operation, errutil.WithCleanup(err, result.Results.Close())
	}
	if status.Status == "failed" {
		return nil, operation, errutil.WithCleanup(fmt.Errorf("failed job returned results without its diagnostic error"), result.Results.Close())
	}
	service := snapshot.processes[status.ProcessID]
	// The persisted selection is checked without requiring execution inputs on a result read.
	request := result.Request
	request.Inputs = nil
	selectionService := service
	description := selectionService.Description
	description.Inputs = nil
	selectionService.Description = description
	request, err = selectionService.Normalize(request)
	if err != nil {
		cause := fmt.Errorf("invalid stored job output selection: %w", err)
		return nil, operation, invalidProviderResult(errors.Join(cause, result.Results.Close()))
	}
	plan, err := e.processResults(ctx, input.Accept, request, result.Results)
	return plan, operation, err
}

func (e *Engine) jobList(ctx context.Context, input Input, snapshot *Snapshot, values common.Query) (*response.Plan, string, error) {
	const operation = "processes.jobs"
	if snapshot.jobs.Lister == nil {
		return nil, operation, common.ErrNotFound
	}
	if input.Method != "GET" && input.Method != "HEAD" {
		return e.methodPlan(input.Accept, "GET, HEAD", operation)
	}
	if err := values.Only("limit", "cursor"); err != nil {
		return nil, operation, err
	}
	if _, err := common.Negotiate(input.Accept, "", []string{common.JSON}); err != nil {
		return nil, operation, err
	}
	limit, err := values.Integer("limit", 10, 1, 1000)
	if err != nil {
		return nil, operation, err
	}
	page, err := snapshot.jobs.Lister.ListJobs(ctx, processes.JobQuery{Limit: limit, Cursor: values["cursor"]})
	if err != nil {
		return nil, operation, err
	}
	if uint64(len(page.Jobs)) > limit {
		return nil, operation, fmt.Errorf("job service exceeded requested page size")
	}
	if page.Jobs == nil {
		page.Jobs = []processes.Status{}
	}
	for i, status := range page.Jobs {
		if err := processes.CheckStatus(status); err != nil {
			return nil, operation, err
		}
		if _, visible := snapshot.processes[status.ProcessID]; !visible {
			return nil, operation, fmt.Errorf("job service returned a job outside this publication")
		}
		page.Jobs[i] = statusLinks(snapshot, status)
	}

	params := url.Values{"limit": {strconv.FormatUint(limit, 10)}}
	if cursor := values["cursor"]; cursor != "" {
		params.Set("cursor", cursor)
	}
	self, err := e.config.Limits.pageLink(snapshot.baseURL+"/jobs", "self", common.JSON, params)
	if err != nil {
		return nil, operation, err
	}
	links := []common.Link{self}
	if page.NextCursor != "" {
		params.Set("cursor", page.NextCursor)
		next, err := e.config.Limits.pageLink(snapshot.baseURL+"/jobs", "next", common.JSON, params)
		if err != nil {
			return nil, operation, err
		}
		links = append(links, next)
	}
	plan, err := jsonPlan(200, struct {
		Jobs  []processes.Status `json:"jobs"`
		Links []common.Link      `json:"links"`
	}{page.Jobs, links}, e.config.Limits.MaxDocumentBytes)
	return plan, operation, err
}

// processResults takes ownership on every path, for both execution and job reads.
func (e *Engine) processResults(ctx context.Context, accept string, request processes.Execute, results processes.Results) (*response.Plan, error) {
	plan, err := processes.EncodeResults(ctx, request, results, e.config.Limits.MaxDocumentBytes)
	if err != nil {
		if plan != nil {
			err = errutil.WithCleanup(err, plan.Finish(0, err))
		}
		return nil, err
	}
	// Part 1 requirement 29 fixes the raw multi-output envelope; formats are
	// selected per output in the execute document, rather than by outer Accept.
	if plan.Status != 204 && !(request.Response == "raw" && len(request.Outputs) > 1) {
		if _, err := common.Negotiate(accept, "", []string{plan.Headers["Content-Type"]}); err != nil {
			return nil, errutil.WithCleanup(err, plan.Finish(0, err))
		}
	}
	return plan, nil
}

func (s *Snapshot) prepareProcesses(services []processes.Service, jobs *processes.Jobs, budget *int, add func(string, any) error) error {
	s.processes = make(map[string]processes.Service, len(services))
	if jobs != nil {
		copy := *jobs
		if copy.Reader == nil {
			return fmt.Errorf("job reader is required")
		}
		s.jobs = &copy
	}
	s.processIDs = make([]string, 0, len(services))
	for _, candidate := range services {
		service, err := candidate.Prepare(*budget)
		if err != nil {
			return err
		}
		id := service.Description.ID
		if _, ok := s.processes[id]; ok {
			return fmt.Errorf("duplicate process id")
		}
		if service.Submitter != nil && s.jobs == nil {
			return fmt.Errorf("asynchronous process requires an external job reader")
		}
		path := "/processes/" + url.PathEscape(id)
		service.Description.Links = append(service.Description.Links,
			s.link(path, "self", common.JSON),
			s.link(path+"/execution", "http://www.opengis.net/def/rel/ogc/1.0/execute", common.JSON))
		if err := add(path, service.Description); err != nil {
			return err
		}
		s.processes[id] = service
		s.processIDs = append(s.processIDs, id)
	}
	slices.Sort(s.processIDs)
	// Large directories always go through processList. Avoid retaining an
	// unreachable, unpaged copy of every description in the metadata budget.
	if len(services) == 0 || len(services) > defaultProcessLimit {
		return nil
	}
	return add("/processes", processDirectory{
		Processes: s.processSummaries(s.processIDs),
		Links:     []common.Link{s.link("/processes", "self", common.JSON)},
	})
}

type processDirectory struct {
	Processes []processes.Description `json:"processes"`
	Links     []common.Link           `json:"links"`
}

func (s *Snapshot) processSummaries(ids []string) []processes.Description {
	summaries := make([]processes.Description, len(ids))
	for i, id := range ids {
		summary := s.processes[id].Description
		summary.Inputs, summary.Outputs = nil, nil
		summaries[i] = summary
	}
	return summaries
}

func statusLinks(snapshot *Snapshot, status processes.Status) processes.Status {
	path := "/jobs/" + url.PathEscape(status.JobID)
	status.Links = append(slices.Clone(status.Links), snapshot.link(path, "self", common.JSON))
	if status.Status == "successful" {
		status.Links = append(status.Links, snapshot.link(path+"/results", "http://www.opengis.net/def/rel/ogc/1.0/results", ""))
	}
	return status
}

func jsonPlan(status int, value any, maxBytes int) (*response.Plan, error) {
	data, err := jsonutil.Marshal(value, maxBytes)
	if err != nil {
		return nil, err
	}
	return response.New(status, response.Bytes(common.JSON, data)), nil
}

func processError(status int, code, description string) *common.Error {
	return &common.Error{Type: "http://www.opengis.net/def/exceptions/ogcapi-processes-1/1.0/" + code, Status: status, Code: code, Description: description}
}
