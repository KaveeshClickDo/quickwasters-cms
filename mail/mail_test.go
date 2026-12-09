package mail

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResend(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer re_test" {
			w.WriteHeader(401)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(200)
	}))
	defer srv.Close()
	r := &Resend{APIKey: "re_test", Endpoint: srv.URL}
	if err := r.Send(context.Background(), Message{From: "a@x", To: []string{"b@x"}, ReplyTo: "c@x", Subject: "Hi", HTML: "<p>x</p>"}); err != nil {
		t.Fatal(err)
	}
	if got["subject"] != "Hi" || got["reply_to"] != "c@x" || got["to"].([]any)[0] != "b@x" {
		t.Fatalf("payload %v", got)
	}
	bad := &Resend{APIKey: "wrong", Endpoint: srv.URL}
	if err := bad.Send(context.Background(), Message{}); err == nil {
		t.Fatal("401 not reported")
	}
}
