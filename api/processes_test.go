package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"net/url"
	"strings"
	"sync"
	"testing"
	"testing/iotest"

	"github.com/mapseekai/ogc-api/api"
	"github.com/mapseekai/ogc-api/common"
	"github.com/mapseekai/ogc-api/processes"
	"github.com/mapseekai/ogc-api/response"
)

func TestProcessResultReadAndSiblingCloseFailure(t *testing.T) {
	var readCloses, siblingCloses int
	s := echoProcess()
	s.Description.Outputs["copy"] = s.Description.Outputs["result"]
	s.Executor = processes.ExecutorFunc(func(context.Context, processes.Execute) (processes.Results, error) {
		bad := &closeCountingBody{Reader: iotest.ErrReader(common.ErrUnavailable), closed: &readCloses}
		sibling := &conditionalCloseBody{Reader: strings.NewReader("42"), close: func() error { siblingCloses++; return common.ErrNotFound }}
		return processes.Results{
			"copy":   {Content: response.Stream(common.JSON, bad, -1)},
			"result": {Content: response.Stream(common.JSON, sibling, 2)},
		}, nil
	})
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	c.Processes = []processes.Service{s}
	e := engine(t, c, 1)
	p, err := e.Handle(t.Context(), api.Input{Method: "POST", EscapedPath: "/ogc/processes/echo/execution", ContentType: common.JSON, Accept: "application/problem+json, application/json", Body: strings.NewReader(`{"inputs":{"message":"x"},"response":"document"}`)})
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(p.Body)
	if err := p.Finish(int64(len(data)), err); err != nil {
		t.Fatal(err)
	}
	var problem common.Problem
	if p.Status != 503 || p.Headers["Retry-After"] != "1" || json.Unmarshal(data, &problem) != nil || problem != common.PublicError(common.ErrUnavailable).Problem() || !errors.Is(p.ProtocolError, common.ErrUnavailable) || !errors.Is(p.ProtocolError, common.ErrNotFound) || readCloses != 1 || siblingCloses != 1 {
		t.Fatal(p.Status, p.Headers, string(data), p.ProtocolError, readCloses, siblingCloses)
	}
}

func TestDismissPreconditions(t *testing.T) {
	for _, tc := range []struct {
		name, id, process, accept string
		want, calls               int
	}{
		{"unknown", "missing", "echo", "image/png", 404, 0},
		{"hidden", "job-1", "private", "image/png", 404, 0},
		{"unacceptable", "job-1", "echo", "image/png", 406, 0},
		{"excluded plain JSON", "job-1", "echo", `application/json;q=0, application/json;profile=""`, 406, 0},
		{"empty list element", "job-1", "echo", ", application/json, ", 200, 1},
		{"cancelled", "job-1", "echo", common.JSON, 408, 0},
		{"valid", "job-1", "echo", common.JSON, 200, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			jobs := &dismissProbe{jobService: &jobService{status: processes.Status{JobID: "job-1", ProcessID: tc.process, Type: "process", Status: "running"}}}
			if tc.name == "cancelled" {
				jobs.cancel = cancel
			}
			c := catalog(&memoryFeatures{}, tileReader("tile"))
			c.Processes = []processes.Service{echoProcess()}
			c.Jobs = &processes.Jobs{Reader: jobs, Dismisser: jobs}
			plan, err := engine(t, c, 1).Handle(ctx, api.Input{Method: "DELETE", EscapedPath: "/ogc/jobs/" + tc.id, Accept: tc.accept})
			if err != nil {
				t.Fatal(err)
			}
			if err := plan.Finish(0, nil); err != nil {
				t.Fatal(err)
			}
			if plan.Status != tc.want || jobs.calls != tc.calls {
				t.Fatalf("status %d, dismissals %d", plan.Status, jobs.calls)
			}
		})
	}
}

func TestExecutionPreferenceDispatch(t *testing.T) {
	for _, tc := range []struct {
		name, header, capability string
		status                   int
		applied                  string
	}{
		{"quoted", `example="alpha, respond-async, beta"`, "both", 200, ""},
		{"escaped", `example="a\", respond-async, b"`, "both", 200, ""},
		{"extension", `example-respond-async`, "async", 201, ""},
		{"quoted only", `example="respond-async"`, "async", 201, ""},
		{"requested", `wait=1, RESPOND-ASYNC; x="a,b"`, "both", 201, "respond-async"},
		{"async only", "respond-async", "async", 201, "respond-async"},
		{"sync only", "respond-async", "sync", 200, ""},
		{"empty value", `respond-async=""`, "both", 201, "respond-async"},
		{"optional whitespace", `wait=1, Respond-Async = ""; key="a,b"`, "both", 201, "respond-async"},
		{"nonempty value", `respond-async="yes"`, "both", 200, ""},
		{"non ASCII token", "re\u017fpond-async", "both", 200, ""},
		{"non ASCII async only", "re\u017fpond-async", "async", 201, ""},
		{"empty value sync only", `respond-async=""`, "sync", 200, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			jobs := &jobService{}
			service := echoProcess()
			executor := service.Executor
			calls := 0
			service.Executor = processes.ExecutorFunc(func(ctx context.Context, request processes.Execute) (processes.Results, error) {
				calls++
				return executor.Execute(ctx, request)
			})
			if tc.capability == "async" {
				service.Executor = nil
			}
			if tc.capability != "sync" {
				service.Submitter = jobs
			}
			c := catalog(&memoryFeatures{}, tileReader("tile"))
			c.Processes = []processes.Service{service}
			c.Jobs = &processes.Jobs{Reader: jobs}
			status, _, headers := read(t, engine(t, c, 1), api.Input{Method: "POST", EscapedPath: "/ogc/processes/echo/execution", ContentType: common.JSON, Prefer: tc.header, Body: strings.NewReader(`{"inputs":{"message":"hello"}}`)})
			if status != tc.status || headers["Preference-Applied"] != tc.applied || calls+jobs.submits != 1 {
				t.Fatalf("status %d, headers %v, executions %d, submissions %d", status, headers, calls, jobs.submits)
			}
			if tc.status == 201 {
				if jobs.submits != 1 || !strings.HasSuffix(headers["Location"], "/jobs/job-1") {
					t.Fatal("missing asynchronous job", headers)
				}
			} else if calls != 1 || headers["Location"] != "" {
				t.Fatal("expected synchronous execution", headers)
			}
		})
	}
}

func TestStoredOutputSelectionError(t *testing.T) {
	jobs := &staleJobReader{jobService: &jobService{status: processes.Status{JobID: "job-1", ProcessID: "echo", Type: "process", Status: "successful"}}}
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	c.Processes = []processes.Service{echoProcess()}
	c.Jobs = &processes.Jobs{Reader: jobs}
	e := engine(t, c, 1)
	plan, err := e.Handle(context.Background(), api.Input{Method: "GET", EscapedPath: "/ogc/jobs/job-1/results"})
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(plan.Body)
	if err := plan.Finish(int64(len(body)), err); err != nil {
		t.Fatal(err)
	}
	public := common.PublicError(plan.ProtocolError)
	if plan.Status != 500 || !strings.Contains(string(body), "NoApplicableCode") || strings.Contains(string(body), "outputs") || jobs.closed != 1 {
		t.Fatalf("status %d, body %s, closed %d", plan.Status, body, jobs.closed)
	}
	if public.Cause == nil || common.PublicError(public.Cause).Code != "InvalidParameterValue" {
		t.Fatalf("missing diagnostic: %+v", public)
	}
	status, _, _ := read(t, e, api.Input{Method: "POST", EscapedPath: "/ogc/processes/echo/execution", ContentType: common.JSON, Body: strings.NewReader(`{"inputs":{"message":"hello"},"outputs":{"retired":{}}}`)})
	if status != 400 {
		t.Fatalf("invalid client selection returned %d", status)
	}
}

func TestJobPageReplay(t *testing.T) {
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	c.Processes = []processes.Service{echoProcess()}
	c.Jobs = &processes.Jobs{Reader: &jobService{}, Lister: pagedJobs{}}
	e := engine(t, c, 1)
	for _, cursor := range []string{"", "a+b%,", "2"} {
		t.Run("cursor="+cursor, func(t *testing.T) {
			input := api.Input{Method: "GET", EscapedPath: "/ogc/jobs", RawQuery: "limit=1&cursor=" + url.QueryEscape(cursor)}
			status, body, _ := read(t, e, input)
			var page struct {
				Links []common.Link
				Jobs  []processes.Status
			}
			if status != 200 || json.Unmarshal(body, &page) != nil || len(page.Links) != 2 || page.Links[0].Rel != "self" || page.Links[1].Rel != "next" || len(page.Jobs) != 1 {
				t.Fatalf("page %d: %s", status, body)
			}
			for _, link := range page.Links {
				u, err := url.Parse(link.Href)
				if err != nil {
					t.Fatal(err)
				}
				want := cursor
				if link.Rel == "next" {
					want = "next+%,"
				}
				if u.Query().Get("cursor") != want || u.Query().Get("limit") != "1" {
					t.Fatalf("wrong parameters: %s", link.Href)
				}
				input.RawQuery = u.RawQuery
				input.EscapedPath = u.EscapedPath()
				code, replay, _ := read(t, e, input)
				if code != 200 || link.Rel == "self" && string(replay) != string(body) {
					t.Fatalf("%s replay: %d %s", link.Rel, code, replay)
				}
			}
		})
	}
}

func TestDismissPreservesVisibleProcessIdentity(t *testing.T) {
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	c.Processes = []processes.Service{echoProcess()}
	c.Jobs = &processes.Jobs{Reader: inconsistentProcessJobs{}, Dismisser: inconsistentProcessJobs{}}
	e := engine(t, c, 1)
	status, data, _ := read(t, e, api.Input{Method: "DELETE", EscapedPath: "/ogc/jobs/job-1"})
	if status == 200 {
		t.Fatalf("dismissed status from an unlisted process escaped validation: status=%d body=%s", status, data)
	}
}

func TestProcessDirectoryAliases(t *testing.T) {
	for _, count := range []int{0, 1, 10, 11, 12} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			c := catalog(&memoryFeatures{}, tileReader("tile"))
			for i := count - 1; i >= 0; i-- {
				s := echoProcess()
				s.Description.ID = fmt.Sprintf("p%02d", i)
				c.Processes = append(c.Processes, s)
			}
			e := engine(t, c, 1)
			for _, q := range []string{"", "limit=1", "limit=2&cursor=1", "limit=0", "cursor="} {
				t.Run("query="+q, func(t *testing.T) {
					in := api.Input{Method: "GET", EscapedPath: "/ogc/processes", RawQuery: q, Scope: "one"}
					status, body, h := read(t, e, in)
					switch {
					case count == 0:
						if status != 404 {
							t.Fatal(status)
						}
					case q == "limit=0" || q == "cursor=":
						if status != 400 {
							t.Fatal(status)
						}
					default:
						var p struct {
							Processes []processes.Description
							Links     []common.Link
						}
						if status != 200 || json.Unmarshal(body, &p) != nil || h["ETag"] == "" || h["Cache-Control"] != "private, no-cache" {
							t.Fatal(status, h)
						}
						start, limit := 0, 10
						if q == "limit=1" {
							limit = 1
						}
						if q == "limit=2&cursor=1" {
							start, limit = 1, 2
						}
						if len(p.Processes) != min(limit, count-start) {
							t.Fatal(len(p.Processes))
						}
						for j, proc := range p.Processes {
							if proc.ID != fmt.Sprintf("p%02d", start+j) {
								t.Fatal(proc.ID)
							}
						}
						if len(p.Links) == 0 || p.Links[0].Rel != "self" || (len(p.Links) > 1) != (start+limit < count) {
							t.Fatal(p.Links)
						}
					}
					for _, method := range []string{"GET", "HEAD"} {
						in.Method = method
						in.EscapedPath = "/ogc/%70rocesses"
						got, data, headers := read(t, e, in)
						if got != status || string(data) != string(body) || headers["Cache-Control"] != h["Cache-Control"] || headers["ETag"] != h["ETag"] {
							t.Fatalf("%s alias differs: status=%d want=%d headers=%v", method, got, status, headers)
						}
						if status == 200 {
							in.IfNoneMatch = h["ETag"]
							code, b, _ := read(t, e, in)
							if code != 304 || len(b) != 0 {
								t.Fatal(code, len(b))
							}
							in.IfNoneMatch = ""
						}
					}
				})
			}
		})
	}
}

func TestProcessDirectoryFormatReplay(t *testing.T) {
	for _, count := range []int{1, 10, 11} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			c := catalog(&memoryFeatures{}, tileReader("tile"))
			c.MetadataCacheControl = "public, max-age=60"
			for i := range count {
				service := echoProcess()
				service.Description.ID = fmt.Sprintf("proc-%02d", i)
				c.Processes = append(c.Processes, service)
			}
			e := engine(t, c, 1)
			in := api.Input{Method: "GET", EscapedPath: "/ogc/%70rocesses"}
			_, _, plain := read(t, e, in)
			in.RawQuery, in.Accept = "f=json", "text/html"
			status, data, h := read(t, e, in)
			cache := c.MetadataCacheControl
			if count > 10 {
				cache = "private, no-cache"
			}
			var directory struct{ Links []common.Link }
			if status != 200 || json.Unmarshal(data, &directory) != nil || h["Cache-Control"] != cache || h["ETag"] == "" || h["ETag"] == plain["ETag"] {
				t.Errorf("status %d: %v, plain %v", status, h, plain)
			}
			for _, link := range directory.Links {
				if link.Rel != "self" {
					continue
				}
				u, err := url.Parse(link.Href)
				if err != nil {
					t.Fatal(err)
				}
				if u.EscapedPath() != "/ogc/processes" || u.Query().Get("f") != "json" || count <= 10 && u.RawQuery != "f=json" {
					t.Errorf("invalid self: %s", link.Href)
				}
				in.EscapedPath, in.RawQuery = u.EscapedPath(), u.RawQuery
				if status, replay, _ := read(t, e, in); status != 200 || string(replay) != string(data) {
					t.Fatal(link.Href, status, string(replay))
				}
				in.EscapedPath, in.RawQuery, in.IfNoneMatch = "/ogc/processes", "f=json", h["ETag"]
				if status, _, _ := read(t, e, in); status != 304 {
					t.Fatal(status)
				}
				return
			}
			t.Fatal("missing self")
		})
	}
}

func TestProcessDirectoryFormatBudget(t *testing.T) {
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	c.Processes = []processes.Service{echoProcess()}
	snapshot := mustDirectorySnapshot(t, c)
	for _, tc := range []struct{ budget, status int }{{len("f=application/json"), 500}, {len("f=application%2Fjson"), 200}} {
		e, err := api.New(api.Config{Catalog: api.Static(snapshot), Limits: api.Limits{MaxQueryBytes: tc.budget}})
		if err != nil {
			t.Fatal(err)
		}
		if code, _, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/processes", RawQuery: "f=application/json"}); code != tc.status {
			t.Errorf("budget %d: %d", tc.budget, code)
		}
	}
}

func TestProcessPageFormatLinks(t *testing.T) {
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	for _, id := range []string{"first", "second"} {
		s := echoProcess()
		s.Description.ID = id
		c.Processes = append(c.Processes, s)
	}
	e := engine(t, c, 1)
	for _, format := range []string{"json", "application/json", ""} {
		t.Run("f="+format, func(t *testing.T) {
			in := api.Input{Method: "GET", EscapedPath: "/ogc/processes", RawQuery: "limit=1", Accept: "application/json"}
			if format != "" {
				in.RawQuery += "&f=" + url.QueryEscape(format)
				in.Accept = "text/html"
			}
			status, body, _ := read(t, e, in)
			var page struct{ Links []common.Link }
			if status != 200 || json.Unmarshal(body, &page) != nil {
				t.Fatal(status, string(body))
			}
			want := map[string]string{"self": "first", "next": "second"}
			for _, link := range page.Links {
				id, ok := want[link.Rel]
				if !ok {
					continue
				}
				delete(want, link.Rel)
				u, err := url.Parse(link.Href)
				if err != nil {
					t.Fatal(err)
				}
				q := u.Query()
				if u.EscapedPath() != "/ogc/processes" || q.Get("f") != format || q.Has("f") != (format != "") || q.Get("limit") != "1" {
					t.Errorf("unexpected %s link: %s", link.Rel, link.Href)
				}
				in.EscapedPath = u.EscapedPath()
				in.RawQuery = u.RawQuery
				status, body, _ = read(t, e, in)
				var got struct{ Processes []processes.Description }
				if status != 200 || json.Unmarshal(body, &got) != nil || len(got.Processes) != 1 || got.Processes[0].ID != id {
					t.Errorf("%s %s: status %d, want 200 with %s", link.Rel, link.Href, status, id)
				}
			}
			if len(want) > 0 {
				t.Fatal("missing links", want)
			}
		})
	}
}

func TestProcessPageLinkLimits(t *testing.T) {
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	for i := range 11 {
		service := echoProcess()
		service.Description.ID = fmt.Sprintf("p%02d", i)
		c.Processes = append(c.Processes, service)
	}
	snapshot, err := api.NewSnapshot(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, query string
		limits      api.Limits
		want        int
	}{
		{"self too long", "f=json&limit=1", api.Limits{MaxQueryBytes: len("f=json&limit=1")}, 500},
		{"next too long", "f=json&limit=1&cursor=9", api.Limits{MaxQueryBytes: len("cursor=9&f=json&limit=1")}, 500},
		{"too many parameters", "f=json&limit=1", api.Limits{MaxParameters: 2}, 500},
		{"exact fit", "f=json&limit=1&cursor=9", api.Limits{MaxQueryBytes: len("cursor=10&f=json&limit=1"), MaxParameters: 3}, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, err := api.New(api.Config{Catalog: api.Static(snapshot), Limits: tc.limits})
			if err != nil {
				t.Fatal(err)
			}
			status, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/processes", RawQuery: tc.query})
			if status != tc.want || status != 200 && strings.Contains(string(data), `"rel":"next"`) {
				t.Fatal(status, string(data))
			}
		})
	}
}

func TestProcessPageCacheScope(t *testing.T) {
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	c.Processes = []processes.Service{echoProcess()}
	c.MetadataCacheControl = "public, max-age=60"
	e := engine(t, c, 1)
	in := api.Input{Method: "GET", EscapedPath: "/ogc/%70rocesses", Scope: "one"}
	if code, _, h := read(t, e, in); code != 200 || h["Cache-Control"] != c.MetadataCacheControl {
		t.Fatal(code, h)
	}
	in.RawQuery = "limit=1"
	status, _, headers := read(t, e, in)
	if status != 200 || headers["Cache-Control"] != "private, no-cache" || headers["ETag"] == "" {
		t.Fatal(status, headers)
	}
	in.Scope, in.IfNoneMatch = "two", headers["ETag"]
	if code, _, h := read(t, e, in); code != 200 || h["ETag"] == in.IfNoneMatch {
		t.Fatal(code, h)
	}
	in.Method = "POST"
	if code, _, h := read(t, e, in); code != 405 || h["Allow"] != "GET, HEAD" {
		t.Fatal(code, h)
	}
}

func TestProcessListPagination(t *testing.T) {
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	for i := range 12 {
		service := echoProcess()
		service.Description.ID = fmt.Sprintf("process-%02d", i)
		c.Processes = append(c.Processes, service)
	}
	e := engine(t, c, 1)
	for _, tc := range []struct {
		query         string
		count, status int
	}{{"", 10, 200}, {"limit=1", 1, 200}, {"limit=2&cursor=10", 2, 200}, {"limit=2&cursor=12", 0, 200}, {"limit=0", 0, 400}, {"limit=", 0, 400}, {"limit=2&cursor=18446744073709551615", 0, 400}, {"limit=2&cursor=-1", 0, 400}, {"limit=2&unknown=1", 0, 400}, {"limit=1&f=", 0, 400}, {"limit=1&f=xml", 0, 400}} {
		t.Run(tc.query, func(t *testing.T) {
			status, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/processes", RawQuery: tc.query})
			if status != tc.status {
				t.Fatalf("%d: %s", status, data)
			}
			if status != 200 {
				return
			}
			var page struct {
				Processes []processes.Description `json:"processes"`
				Links     []common.Link           `json:"links"`
			}
			if err := json.Unmarshal(data, &page); err != nil {
				t.Fatal(err)
			}
			if len(page.Processes) != tc.count {
				t.Fatalf("wrong page size: %s", data)
			}
			if tc.query == "limit=1" && (len(page.Links) != 2 ||
				page.Links[0].Href != c.BaseURL+"/processes?cursor=0&limit=1" ||
				page.Links[1].Href != c.BaseURL+"/processes?cursor=1&limit=1" || page.Processes[0].ID != "process-00") {
				t.Fatalf("unstable pagination: %s", data)
			}
		})
	}
}

func TestProcessResultNegotiationClosesBeforeReturn(t *testing.T) {
	// A single result-construction path handles sync and job reads; exercise an
	// unacceptable synchronous result and verify the stream is closed before return.
	closed := 0
	service := echoProcess()
	service.Executor = processes.ExecutorFunc(func(context.Context, processes.Execute) (processes.Results, error) {
		return processes.Results{"result": {Content: response.Stream(common.JSON, &closeCountingBody{Reader: strings.NewReader(`"x"`), closed: &closed}, 3)}}, nil
	})
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	c.Processes = []processes.Service{service}
	e := engine(t, c, 1)
	status, _, _ := read(t, e, api.Input{Method: "POST", EscapedPath: "/ogc/processes/echo/execution", ContentType: common.JSON, Accept: "image/png", Body: strings.NewReader(`{"inputs":{"message":"x"}}`)})
	if status != 406 || closed != 1 {
		t.Fatalf("status=%d closes=%d", status, closed)
	}
}

func TestProcessRawMultipartUsesOutputSelection(t *testing.T) {
	service := echoProcess()
	service.Description.Outputs["copy"] = processes.OutputDescription{Schema: json.RawMessage(`{"type":"string"}`)}
	service.Executor = processes.ExecutorFunc(func(_ context.Context, request processes.Execute) (processes.Results, error) {
		results := make(processes.Results, len(request.Outputs))
		for name := range request.Outputs {
			results[name] = processes.Value{JSON: request.Inputs["message"]}
		}
		return results, nil
	})
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	c.Processes = []processes.Service{service}
	e := engine(t, c, 1)
	status, data, headers := read(t, e, api.Input{Method: "POST", EscapedPath: "/ogc/processes/echo/execution", ContentType: common.JSON, Accept: common.JSON, Body: strings.NewReader(`{"inputs":{"message":"hello"},"response":"raw"}`)})
	media, parameters, err := mime.ParseMediaType(headers["Content-Type"])
	if status != 200 || err != nil || media != "multipart/related" {
		t.Fatal(status, headers, string(data), err)
	}
	reader := multipart.NewReader(strings.NewReader(string(data)), parameters["boundary"])
	for _, name := range []string{"copy", "result"} {
		part, err := reader.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		value, err := io.ReadAll(part)
		if err != nil || part.Header.Get("Content-ID") != name || part.Header.Get("Content-Type") != common.JSON || string(value) != `"hello"` {
			t.Fatal(part.Header, string(value), err)
		}
	}
	if _, err := reader.NextPart(); err != io.EOF {
		t.Fatal("unexpected trailing part", err)
	}
	status, _, _ = read(t, e, api.Input{Method: "POST", EscapedPath: "/ogc/processes/echo/execution", ContentType: common.JSON, Accept: "image/png", Body: strings.NewReader(`{"inputs":{"message":"hello"},"response":"document"}`)})
	if status != 406 {
		t.Fatal("document negotiation changed", status)
	}
}

func TestProcessValidationNegotiatesJSON(t *testing.T) {
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	c.Processes = []processes.Service{echoProcess()}
	e := engine(t, c, 1)
	for _, accept := range []string{common.JSON, common.ProblemJSON, ""} {
		status, data, headers := read(t, e, api.Input{Method: "POST", EscapedPath: "/ogc/processes/echo/execution", ContentType: common.JSON, Accept: accept, Body: strings.NewReader(`{"inputs":{"message":42}}`)})
		want := accept
		if want == "" {
			want = common.ProblemJSON
		}
		if status != 400 || headers["Content-Type"] != want || headers["Vary"] != "Accept" || !json.Valid(data) || !strings.Contains(string(data), "InvalidParameterValue") {
			t.Fatal(status, headers, string(data))
		}
	}
}

func TestExecutionBodyLimits(t *testing.T) {
	const doc = `{"inputs":{"message":"hello"}}`
	const size = int64(len(doc))
	for _, limit := range []int64{size - 1, size, math.MaxInt64 - 1, math.MaxInt64} {
		service := echoProcess()
		validated := false
		service.Validate = func(context.Context, processes.Execute) error { validated = true; return nil }
		c := catalog(&memoryFeatures{}, tileReader("tile"))
		c.Processes = []processes.Service{service}
		e, err := api.New(api.Config{Catalog: api.Static(mustDirectorySnapshot(t, c)), Limits: api.Limits{MaxBodyBytes: limit}})
		if err != nil {
			t.Fatal(err)
		}
		status, data, _ := read(t, e, api.Input{Method: "POST", EscapedPath: "/ogc/processes/echo/execution", ContentType: common.JSON, Body: strings.NewReader(doc)})
		if limit < size && (status != 413 || validated) || limit >= size && (status != 200 || !validated) {
			t.Errorf("limit %d: %d %s validated=%v", limit, status, data, validated)
		}
	}
}

func TestSyncProcessEndToEnd(t *testing.T) {
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	c.Processes = []processes.Service{echoProcess()}
	e := engine(t, c, 8)
	for _, path := range []string{"/ogc/processes", "/ogc/processes/echo"} {
		status, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: path})
		if status != 200 || !strings.Contains(string(data), "sync-execute") {
			t.Fatal(status, string(data))
		}
		if strings.Contains(string(data), "async-execute") {
			t.Fatal("advertised absent submitter")
		}
	}
	tests := []struct {
		body, contentType, prefer string
		status                    int
		want                      string
	}{
		{`{"inputs":{"message":"hello"}}`, common.JSON, "", 200, `"hello"`},
		{`{"inputs":{"message":"hello"},"response":"document"}`, common.JSON, "", 200, `{"result":"hello"}`},
		{`{"inputs":{"message":"hello"}}`, common.JSON, "respond-async", 200, `"hello"`},
		{`{"inputs":{"message":1}}`, common.JSON, "", 400, "InvalidParameterValue"},
		{`{}`, common.JSON, "", 400, "InvalidParameterValue"},
		{`{"inputs":{"message":"hello"}}`, "text/plain", "", 415, "UnsupportedMediaType"},
		{`{"inputs":{"message":"hello"},"mode":"async"}`, common.JSON, "", 400, "InvalidParameterValue"},
		{`{"inputs":{"message":"hello"},"outputs":{"unknown":{}}}`, common.JSON, "", 400, "InvalidParameterValue"},
	}
	for i, tt := range tests {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			status, data, _ := read(t, e, api.Input{Method: "POST", EscapedPath: "/ogc/processes/echo/execution", Body: strings.NewReader(tt.body), ContentType: tt.contentType, Prefer: tt.prefer})
			if status != tt.status || !strings.Contains(string(data), tt.want) {
				t.Fatal(status, string(data))
			}
		})
	}
	status, data, _ := read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/processes/missing"})
	if status != 404 || !strings.Contains(string(data), "/no-such-process") {
		t.Fatal(status, string(data))
	}
}

func TestJobNotFoundDiagnostic(t *testing.T) {
	cause := fmt.Errorf("private status detail: %w", common.ErrNotFound)
	jobs := &missingJob{jobService: &jobService{}, err: cause}
	service := echoProcess()
	service.Submitter = jobs
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	c.Processes = []processes.Service{service}
	c.Jobs = &processes.Jobs{Reader: jobs}
	observed := map[string]error{}
	e, err := api.New(api.Config{Catalog: api.Static(mustDirectorySnapshot(t, c)), Observer: func(ev api.Event) { observed[ev.Stage] = ev.Error }})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := e.Handle(t.Context(), api.Input{Method: "GET", EscapedPath: "/ogc/jobs/missing/results"})
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(plan.Body)
	if finishErr := plan.Finish(int64(len(body)), err); err != nil || finishErr != nil {
		t.Fatal(err, finishErr)
	}
	var p common.Problem
	if plan.Status != 404 || json.Unmarshal(body, &p) != nil || p.Status != 404 || !strings.HasSuffix(p.Type, "/no-such-job") || strings.Contains(string(body), "private status detail") {
		t.Fatal(plan.Status, string(body))
	}
	observed["protocol"] = plan.ProtocolError
	for _, stage := range []string{"protocol", "business", "handoff", "finish"} {
		if !errors.Is(observed[stage], cause) || !errors.Is(observed[stage], common.ErrNotFound) {
			t.Errorf("%s lost cause: %v", stage, observed[stage])
		}
	}
}

func TestExternalAsyncJobs(t *testing.T) {
	jobs := &jobService{}
	service := echoProcess()
	service.Submitter = jobs
	c := catalog(&memoryFeatures{}, tileReader("tile"))
	c.Processes = []processes.Service{service}
	c.Jobs = &processes.Jobs{Reader: jobs, Lister: jobs, Dismisser: jobs}
	e := engine(t, c, 8)
	status, data, headers := read(t, e, api.Input{Method: "POST", EscapedPath: "/ogc/processes/echo/execution", ContentType: common.JSON, Prefer: "respond-async", Body: strings.NewReader(`{"inputs":{"message":"hello"},"response":"document"}`)})
	if status != 201 || !strings.Contains(string(data), "job-1") || headers["Location"] != "https://example.test/ogc/jobs/job-1" {
		t.Fatal(status, string(data), headers)
	}
	status, data, _ = read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/jobs/job-1/results"})
	if status != 404 || !strings.Contains(string(data), "/result-not-ready") {
		t.Fatal(status, string(data))
	}
	jobs.mu.Lock()
	jobs.status.Status = "successful"
	jobs.mu.Unlock()
	status, data, _ = read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/jobs/job-1/results"})
	if status != 200 || string(data) != `{"result":"done"}` {
		t.Fatal(status, string(data))
	}
	for _, path := range []string{"/ogc/jobs", "/ogc/jobs/job-1"} {
		status, _, _ = read(t, e, api.Input{Method: "GET", EscapedPath: path})
		if status != 200 {
			t.Fatal(path, status)
		}
	}
	status, data, _ = read(t, e, api.Input{Method: "DELETE", EscapedPath: "/ogc/jobs/job-1"})
	if status != 200 || !strings.Contains(string(data), "dismissed") {
		t.Fatal(status, string(data))
	}
	status, data, _ = read(t, e, api.Input{Method: "GET", EscapedPath: "/ogc/jobs/unknown/results"})
	if status != 404 || !strings.Contains(string(data), "/no-such-job") {
		t.Fatal(status, string(data))
	}
}

func BenchmarkProcessPage(b *testing.B) {
	for _, count := range []int{12, 1000, 10000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			c := api.Catalog{Title: "Benchmark", BaseURL: "https://example.org/ogc"}
			for i := range count {
				s := echoProcess()
				s.Description.ID = fmt.Sprintf("p%05d", i)
				c.Processes = append(c.Processes, s)
			}
			e := engine(b, c, 1)
			input := api.Input{Method: "GET", EscapedPath: "/ogc/processes", RawQuery: "limit=1"}
			b.ReportAllocs()
			for b.Loop() {
				p, err := e.Handle(context.Background(), input)
				if err != nil {
					b.Fatal(err)
				}
				n, err := io.Copy(io.Discard, p.Body)
				if err = p.Finish(n, err); err != nil || p.Status != 200 {
					b.Fatal(p.Status, err)
				}
			}
		})
	}
}

type missingJob struct {
	*jobService
	err error
}

func (j *missingJob) Status(context.Context, string) (processes.Status, error) {
	return processes.Status{}, j.err
}

type dismissProbe struct {
	*jobService
	cancel context.CancelFunc
	calls  int
}

func (p *dismissProbe) Status(ctx context.Context, id string) (processes.Status, error) {
	status, err := p.jobService.Status(ctx, id)
	if p.cancel != nil {
		p.cancel()
	}
	return status, err
}

func (p *dismissProbe) Dismiss(ctx context.Context, id string) (processes.Status, error) {
	p.calls++
	return p.jobService.Dismiss(ctx, id)
}

type staleJobReader struct {
	*jobService
	closed int
}

func (j *staleJobReader) Results(context.Context, string) (processes.JobResults, error) {
	stream := &closeCountingBody{Reader: strings.NewReader("x"), closed: &j.closed}
	return processes.JobResults{
		Request: processes.Execute{Outputs: map[string]processes.Output{"retired": {}}},
		Results: processes.Results{"retired": {Content: response.Stream("text/plain", stream, 1)}},
	}, nil
}

type pagedJobs struct{}

func (pagedJobs) ListJobs(_ context.Context, q processes.JobQuery) (processes.JobPage, error) {
	id := "first"
	if q.Cursor != "" {
		id = "second"
	}
	page := processes.JobPage{Jobs: []processes.Status{{JobID: id, ProcessID: "echo", Type: "process", Status: "running"}}}
	if q.Cursor != "next+%," {
		page.NextCursor = "next+%,"
	}
	return page, nil
}

type inconsistentProcessJobs struct{}

func (inconsistentProcessJobs) Status(context.Context, string) (processes.Status, error) {
	return processes.Status{JobID: "job-1", ProcessID: "echo", Type: "process", Status: "running"}, nil
}

func (inconsistentProcessJobs) Results(context.Context, string) (processes.JobResults, error) {
	return processes.JobResults{}, nil
}

func (inconsistentProcessJobs) Dismiss(context.Context, string) (processes.Status, error) {
	return processes.Status{JobID: "job-1", ProcessID: "hidden-process", Type: "process", Status: "dismissed", Message: "hidden provider details"}, nil
}

type closeCountingBody struct {
	io.Reader
	closed *int
}

func (b *closeCountingBody) Close() error { *b.closed++; return nil }

func echoProcess() processes.Service {
	return processes.Service{
		Description: processes.Description{ID: "echo", Version: "1.0.0", Inputs: map[string]processes.Input{"message": {Schema: json.RawMessage(`{"type":"string"}`)}}, Outputs: map[string]processes.OutputDescription{"result": {Schema: json.RawMessage(`{"type":"string"}`)}}},
		Validate: func(_ context.Context, request processes.Execute) error {
			var message string
			if err := json.Unmarshal(request.Inputs["message"], &message); err != nil {
				return common.Invalid("message")
			}
			return nil
		},
		Executor: processes.ExecutorFunc(func(_ context.Context, request processes.Execute) (processes.Results, error) {
			return processes.Results{"result": {JSON: request.Inputs["message"]}}, nil
		}),
	}
}

type jobService struct {
	mu        sync.Mutex
	status    processes.Status
	selection processes.Execute
	submits   int
}

func (j *jobService) Submit(_ context.Context, request processes.Execute) (processes.Status, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.submits++
	j.selection = request
	j.status = processes.Status{JobID: "job-1", ProcessID: "echo", Type: "process", Status: "accepted"}
	return j.status, nil
}

func (j *jobService) Status(_ context.Context, id string) (processes.Status, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if id != j.status.JobID {
		return processes.Status{}, common.ErrNotFound
	}
	return j.status, nil
}

func (j *jobService) Results(_ context.Context, id string) (processes.JobResults, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if id != j.status.JobID {
		return processes.JobResults{}, common.ErrNotFound
	}
	selection := j.selection
	selection.Outputs = map[string]processes.Output{"result": {TransmissionMode: "value"}}
	return processes.JobResults{Request: selection, Results: processes.Results{"result": {JSON: json.RawMessage(`"done"`)}}}, nil
}

func (j *jobService) Dismiss(_ context.Context, id string) (processes.Status, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if id != j.status.JobID {
		return processes.Status{}, common.ErrNotFound
	}
	j.status.Status = "dismissed"
	return j.status, nil
}

func (j *jobService) ListJobs(_ context.Context, _ processes.JobQuery) (processes.JobPage, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return processes.JobPage{Jobs: []processes.Status{j.status}}, nil
}
