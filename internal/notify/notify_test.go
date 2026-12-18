package notify

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arjunsingh-glitch/stackwatch/internal/store"
)

func TestPublicIP(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "10.0.0.5", "192.168.1.1", "172.16.0.1", "169.254.169.254", "100.64.0.1", "::1", "fd00::1", "0.0.0.0"} {
		if PublicIP(net.ParseIP(s)) {
			t.Errorf("%s should be internal", s)
		}
	}
	for _, s := range []string{"8.8.8.8", "1.1.1.1", "2606:4700::1111"} {
		if !PublicIP(net.ParseIP(s)) {
			t.Errorf("%s should be public", s)
		}
	}
}

func TestRefusesInternalWebhook(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	err := NewSender(false).Send(context.Background(), store.Webhook{URL: srv.URL, Format: "json"}, []store.Signal{{ID: 1}})
	if !errors.Is(err, ErrPrivateAddress) {
		t.Fatalf("want ErrPrivateAddress, got %v", err)
	}
	if err := NewSender(true).Send(context.Background(), store.Webhook{URL: srv.URL, Format: "json"}, []store.Signal{{ID: 1}}); err != nil {
		t.Fatalf("allowed private: %v", err)
	}
}

func TestSlackTextEscapes(t *testing.T) {
	txt := SlackText([]store.Signal{{CompanyName: "<!channel>", Kind: "growth", Evidence: "opened 3 <@U1> roles",
		JobURL: "https://x.test/a?b=1>c", JobTitle: "SDR|x"}})
	if strings.Contains(txt, "<!channel>") || strings.Contains(txt, "<@U1>") || strings.Contains(txt, "1>c") {
		t.Errorf("unescaped: %s", txt)
	}
}
