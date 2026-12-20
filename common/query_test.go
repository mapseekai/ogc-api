package common_test

import (
	"net/url"
	"reflect"
	"testing"

	"github.com/mapseekai/ogc-api/common"
)

func TestQueryFromValues(t *testing.T) {
	values := url.Values{"Tag": {"a+b,c%2C"}, "empty": {""}, "tag": {"值"}}
	const bytes = len("Taga+b,c%2Cemptytag值")
	got, err := common.QueryFromValues(values, bytes, 3)
	want := common.Query{"Tag": "a+b,c%2C", "empty": "", "tag": "值"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("query = %#v, %v", got, err)
	}
	values["Tag"][0] = "changed"
	if got["Tag"] != want["Tag"] {
		t.Fatal("changing transport values changed the parsed query")
	}
	if got, err := common.QueryFromValues(nil, 1, 1); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}

	for _, tc := range []struct {
		name         string
		values       url.Values
		bytes, count int
		status       int
	}{
		{"repeated key", url.Values{"a": {"a", "b"}}, 16, 2, 400},
		{"count occurrences", url.Values{"a": {"a", "b"}}, 16, 1, 400},
		{"count repeated key bytes", url.Values{"abc": {"x", "y"}}, 7, 2, 414},
		{"byte length", url.Values{"a": {"值"}}, 3, 2, 414},
		{"empty key", url.Values{"": {"a"}}, 16, 2, 400},
		{"empty slice", url.Values{"a": {}}, 16, 2, 400},
		{"bad UTF-8 key", url.Values{"\xff": {"a"}}, 16, 2, 400},
		{"bad UTF-8 value", url.Values{"a": {"\xff"}}, 16, 2, 400},
		{"unbounded bytes", nil, 0, 2, 400},
		{"unbounded count", nil, 16, 0, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := common.QueryFromValues(tc.values, tc.bytes, tc.count)
			if err == nil || got != nil || common.PublicError(err).Status != tc.status {
				t.Fatalf("query = %#v, %v, want status %d", got, err, tc.status)
			}
			if tc.name == "count occurrences" && common.PublicError(err).Description != common.Invalid("query parameter count").Description {
				t.Fatal("duplicate reached single-value validation before count limit")
			}
		})
	}
}

func TestDatetimeSeparatorCase(t *testing.T) {
	const raw = "2026-10-14t00:00:00.000000001z"
	if _, err := common.ParseDatetime(raw); err == nil {
		t.Fatal("default parser accepted lowercase separators")
	}
	got, err := (common.DatetimeOptions{}).Parse(raw)
	if err != nil || !got.Instant || got.Start.Nanosecond() != 1 {
		t.Fatalf("explicit options: %+v, %v", got, err)
	}
}

func TestDatetimeNanosecondPrecision(t *testing.T) {
	for name, parse := range map[string]func(string) (common.Interval, error){
		"default": common.ParseDatetime, "strict": common.DatetimeOptions{}.Parse, "leap": common.DatetimeOptions{AllowLeapSecond: true}.Parse,
	} {
		t.Run(name, func(t *testing.T) {
			const prefix = "2026-10-14T00:00:00"
			for _, suffix := range []string{".0000000001Z", ".12345678901Z", ".0000000009Z/" + prefix + ".0000000001Z", "+24:00", "+00:60", ",5Z"} {
				if _, err := parse(prefix + suffix); err == nil {
					t.Errorf("accepted %s", prefix+suffix)
				}
			}
			for _, raw := range []string{"2026-10-14T0:00:00Z", "../" + prefix + ".0000000001Z", "2016-12-31T23:59:60.0000000001Z"} {
				if _, err := parse(raw); err == nil {
					t.Errorf("accepted %s", raw)
				}
			}
			for _, suffix := range []string{".123456789Z", ".123456789000Z/..", ".123456789Z/2026-10-13T23:00:00.1234567890-01:00"} {
				got, err := parse(prefix + suffix)
				if err != nil || got.Start == nil || got.Start.Nanosecond() != 123456789 {
					t.Errorf("%s: %+v, %v", suffix, got, err)
				}
			}
		})
	}
}

func TestQueryValidation(t *testing.T) {
	for _, raw := range []string{"limit=1&limit=2", "%6cimit=1&limit=2", "bbox=%zz", "a=%FF", "=x", "a=1;b=2"} {
		t.Run(raw, func(t *testing.T) {
			if _, err := common.ParseQuery(raw, 1024, 10); err == nil {
				t.Fatalf("accepted %q", raw)
			}
		})
	}
	for _, raw := range []string{"170,-10,-170,10", "1,2,1,2", "0,0,0,1,1,10"} {
		t.Run("valid_bbox_"+raw, func(t *testing.T) {
			if _, err := common.ParseBBox(raw, true); err != nil {
				t.Fatal(raw, err)
			}

		})
	}
	for _, raw := range []string{"NaN,0,1,2", "0,0,Inf,2", "0,5,1,2", "0,0,1", "0,0,1,2,3", "181,0,1,1"} {
		t.Run("invalid_bbox_"+raw, func(t *testing.T) {
			if _, err := common.ParseBBox(raw, true); err == nil {
				t.Fatalf("accepted bbox %s", raw)
			}

		})
	}
	for _, raw := range []string{"2026-10-14T00:00:00Z", "../2026-10-14T00:00:00Z", "2026-10-14T00:00:00Z/.."} {
		t.Run("valid_datetime_"+raw, func(t *testing.T) {
			if _, err := common.ParseDatetime(raw); err != nil {
				t.Fatal(err)
			}

		})
	}
	for _, raw := range []string{"", "2026-10-14", "../..", "2026-10-15T00:00:00Z/2026-10-14T00:00:00Z"} {
		t.Run("invalid_datetime_"+raw, func(t *testing.T) {
			if _, err := common.ParseDatetime(raw); err == nil {
				t.Fatal("accepted datetime", raw)
			}

		})
	}
	q, err := common.ParseQuery("Limit=2", 100, 10)
	if err != nil {
		t.Fatal(err)
	}
	if err = q.Only("limit"); err == nil {
		t.Fatal("API query names must be case-sensitive")
	}
}

func FuzzParse(f *testing.F) {
	for _, raw := range []string{"bbox=170,-10,-170,10", "limit=10", "a=%ff", "datetime=../2026-01-01T00:00:00Z"} {
		f.Add(raw)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		q, err := common.ParseQuery(raw, 1024, 32)
		if err == nil {
			if value, ok := q["bbox"]; ok {
				_, _ = common.ParseBBox(value, true)
			}
			if value, ok := q["datetime"]; ok {
				_, _ = common.ParseDatetime(value)
			}
		}
	})
}

func TestStrictDatetime(t *testing.T) {
	o := common.DatetimeOptions{AllowLeapSecond: true}
	for _, raw := range []string{"2016-12-31t23:59:60.5z", "2017-01-01T00:59:60.5+01:00", "2017-01-01T00:00:00.5Z"} {
		interval, err := o.Parse(raw)
		if err != nil || !interval.Instant || interval.Start.UnixNano() != 1483228800500000000 {
			t.Fatalf("%s: %+v %v", raw, interval, err)
		}
	}
	for _, raw := range []string{"../2017-01-01T00:00:00Z", "2016-12-31T23:59:60Z/..", "2016-12-31T23:59:60Z/2017-01-01T00:00:00Z"} {
		if _, err := o.Parse(raw); err != nil {
			t.Fatal(raw, err)
		}
	}
	for _, raw := range []string{"../..", "/", "2017-01-01T01:00:00Z/2017-01-01T00:00:00Z", "2017-01-01T00:00:00+24:00", "2017-01-01T00:00:00+00:60", "2017-01-01T00:00:00,5Z", "2016-12-30T23:59:60Z", "2016-12-31T22:59:60Z", "2016-12-31T23:59:60+01:00", "2016-12-31T3:59:00Z"} {
		_, err := o.Parse(raw)
		if err == nil || common.PublicError(err).Description != common.Invalid("datetime").Description {
			t.Fatalf("%q: %v", raw, err)
		}
	}
	if _, err := (common.DatetimeOptions{}).Parse("2016-12-31T23:59:60Z"); err == nil {
		t.Fatal("leap seconds must be opt-in")
	}
	if _, err := common.ParseDatetime("2016-12-31t23:59:60z"); err == nil {
		t.Fatal("legacy behavior changed")
	}
}
