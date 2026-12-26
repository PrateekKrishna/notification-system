package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChannelEnabled(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		want    bool
		wantErr bool
	}{
		{"opted in", 200, `[{"channel":"email","enabled":true}]`, true, false},
		{"opted out", 200, `[{"channel":"email","enabled":false}]`, false, false},
		{"other channel", 200, `[{"channel":"sms","enabled":true}]`, false, false},
		{"no preferences", 404, `{}`, false, false},
		{"service error must be retried, not skipped", 500, `{}`, false, true},
		{"bad body", 200, `oops`, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(c.status)
				w.Write([]byte(c.body))
			}))
			defer srv.Close()
			got, err := channelEnabled(srv.URL, "u1", "email")
			if got != c.want || (err != nil) != c.wantErr {
				t.Errorf("got %v, %v; want %v, error %v", got, err, c.want, c.wantErr)
			}
		})
	}
}

func TestEmailMessageBlocksInjection(t *testing.T) {
	msg := string(emailMessage("a@x.com", "b@x.com\r\nBcc: c@x.com", "<script>hi</script>"))
	if strings.Contains(msg, "\r\nBcc:") {
		t.Error("recipient was able to add a header")
	}
	if strings.Contains(msg, "<script>") {
		t.Error("message HTML was not escaped")
	}
}
