package tectonic

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
)

func TestCreateRequest(t *testing.T) {
	var got map[string]any
	c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/guilds/g/requests" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"request_id":5,"kind":"split","status":"pending","points":30,"user_ids":["1"],"members":[{"user_id":"1","points":10,"awarded":true}]}`))
	})
	r, err := c.CreateRequest(context.Background(), "g", NewMemberRequest{Kind: RequestKindSplit, UserIDs: []string{"1"}, PointSource: "split_high"})
	if err != nil {
		t.Fatal(err)
	}
	if r.RequestID != 5 || r.Points != 30 || len(r.Members) != 1 || *r.Members[0].Points != 10 {
		t.Fatalf("decoded %+v", r)
	}
	// Only the kind's fields are sent.
	if got["point_source"] != "split_high" || got["boss_name"] != nil || got["value"] != nil {
		t.Fatalf("sent %v", got)
	}
}

func TestApproveRequestResolved(t *testing.T) {
	c := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/guilds/g/requests/5/approve" {
			t.Errorf("path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(`{"code":1044,"message":"Request was already approved or denied"}`))
	})
	_, err := c.ApproveRequest(context.Background(), "g", 5)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != CodeRequestResolved || !apiErr.Code.Known() {
		t.Fatalf("got %v", err)
	}
}
