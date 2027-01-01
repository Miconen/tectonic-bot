package tectonic

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestReadChanges(t *testing.T) {
	stream := ": ping\n\n" +
		"id: 7\nevent: records.changed\ndata: {\"guild_id\":\"g\",\"bosses\":[\"vardorvis\"]}\n\n" +
		"id: 7\r\nevent: points.changed\r\ndata: {\"guild_id\":\"g\",\"user_ids\":[\"a\",\"b\"]}\r\n\r\n" +
		"id: 8\nevent: something.new\ndata: {}\n\n" +
		"id: 8\nevent: requests.created\ndata: {\"guild_id\":\"g\",\"request_ids\":[4]}\n\n" +
		"id: 8\nevent: requests.resolved\ndata: {\"guild_id\":\"g\",\"request_ids\":[3]}\n\n" +
		"id: 9\nevent: records.changed\ndata: not json\n\n"

	var got []Change
	err := readChanges(bufio.NewReader(strings.NewReader(stream)), func(c Change) { got = append(got, c) })
	if err == nil {
		t.Fatal("want an error when the stream ends")
	}
	want := []Change{
		{ActionID: "7", Records: &RecordsChanged{GuildID: "g", Bosses: []string{"vardorvis"}}},
		{ActionID: "7", Points: &PointsChanged{GuildID: "g", UserIDs: []string{"a", "b"}}},
		{ActionID: "8", Requests: &RequestsResolved{GuildID: "g", RequestIDs: []int64{3}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestStreamChanges(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/changes" || r.Header.Get("Authorization") != "key" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("id: 1\nevent: points.changed\ndata: {\"guild_id\":\"g\",\"user_ids\":[\"a\"]}\n\n"))
	}))
	defer srv.Close()

	opened := false
	var got []Change
	err := New(srv.URL, "key").StreamChanges(context.Background(), func() { opened = true }, func(c Change) { got = append(got, c) })
	if err == nil || !opened || len(got) != 1 || got[0].Points.UserIDs[0] != "a" {
		t.Fatalf("err %v, opened %v, got %+v", err, opened, got)
	}

	opened = false
	if err := New(srv.URL, "wrong").StreamChanges(context.Background(), func() { opened = true }, nil); err == nil || opened {
		t.Fatalf("bad key: err %v, opened %v", err, opened)
	}
}
