package thanos

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestQueryAndRange(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.Header.Get("X-Scope-OrgID") != "team-a" {
			t.Errorf("missing tenant header")
		}
		if r.Method == http.MethodPost && r.Form.Get("dedup") != "true" || r.Method == http.MethodPost && r.Form.Get("partial_response") != "true" {
			t.Errorf("thanos params missing: %v", r.Form)
		}
		switch r.URL.Path {
		case "/api/v1/query":
			_, err := w.Write([]byte(`{"status":"success","warnings":["store x unavailable"],"data":{"resultType":"vector","result":[
				{"metric":{"pod":"a"},"value":[1700000000,"1.5"]},
				{"metric":{"pod":"b"},"value":[1700000000,"NaN"]}]}}`))
			if err != nil {
				t.Error(err)
			}
		case "/api/v1/query_range":
			_, err := w.Write([]byte(`{"status":"success","data":{"resultType":"matrix","result":[
				{"metric":{"pod":"a"},"values":[[1700000000,"1"],[1700000060,"+Inf"],[1700000120,"2"]]}]}}`))
			if err != nil {
				t.Error(err)
			}
		case "/api/v1/stores":
			http.NotFound(w, r)
		default:
			w.WriteHeader(400)
			if _, err := w.Write([]byte(`{"status":"error","errorType":"bad_data","error":"parse error"}`)); err != nil {
				t.Error(err)
			}
		}
	}))
	defer srv.Close()
	c, err := New(Config{URL: srv.URL, Headers: map[string]string{"X-Scope-OrgID": "team-a"}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	samples, warnings, err := c.Query(ctx, "up", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 1 || samples[0].Value != 1.5 || samples[0].Metric["pod"] != "a" {
		t.Errorf("samples = %+v (NaN must be dropped)", samples)
	}
	if len(warnings) != 1 {
		t.Errorf("warnings = %v", warnings)
	}

	series, _, err := c.QueryRange(ctx, "up", time.Unix(1700000000, 0), time.Unix(1700000120, 0), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(series) != 1 || len(series[0].Points) != 2 {
		t.Errorf("series = %+v (Inf must be dropped)", series)
	}

	if _, err := c.Get(ctx, "/api/v1/stores", nil, nil); err != ErrNotFound {
		t.Errorf("stores err = %v, want ErrNotFound", err)
	}
	if _, err := c.Get(ctx, "/api/v1/other", nil, nil); err == nil || err.Error() != "bad_data: parse error" {
		t.Errorf("err = %v", err)
	}
}

func TestQuote(t *testing.T) {
	if got := Quote(`a"b\c`); got != `"a\"b\\c"` {
		t.Errorf("Quote = %s", got)
	}
}
