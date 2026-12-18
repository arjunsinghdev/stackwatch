// Package notify delivers new signals to Slack incoming webhooks or to any
// HTTP endpoint as JSON.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"

	"github.com/arjunsingh-glitch/stackwatch/internal/store"
)

// Sender posts signals to webhooks.
type Sender struct {
	HTTP *http.Client
}

// ErrPrivateAddress is returned when a webhook resolves to an internal address.
var ErrPrivateAddress = errors.New("webhook points at a private or internal address")

// NewSender returns a sender with a short timeout, so a slow receiver
// cannot hold up polling. Unless allowPrivate is set, it refuses to connect
// to loopback, private, link-local (cloud metadata) and other internal
// addresses, checked on the resolved IP at dial time so DNS tricks do not
// get around it, and it does not follow redirects.
func NewSender(allowPrivate bool) *Sender {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	if !allowPrivate {
		dialer.Control = func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || !PublicIP(ip) {
				return ErrPrivateAddress
			}
			return nil
		}
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = dialer.DialContext
	tr.Proxy = nil
	return &Sender{HTTP: &http.Client{
		Timeout:   10 * time.Second,
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

// PublicIP reports whether ip is a normal internet address.
func PublicIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() {
		return false
	}
	// Carrier-grade NAT 100.64.0.0/10 is internal too.
	if v4 := ip.To4(); v4 != nil && v4[0] == 100 && v4[1]&0xc0 == 64 {
		return false
	}
	return true
}

// Send delivers signals to one webhook. Slack gets one message with up to
// 20 lines; JSON receivers get the full list.
func (s *Sender) Send(ctx context.Context, w store.Webhook, sigs []store.Signal) error {
	if len(sigs) == 0 {
		return nil
	}
	var body []byte
	var err error
	switch w.Format {
	case "slack":
		body, err = json.Marshal(map[string]string{"text": SlackText(sigs)})
	default:
		body, err = json.Marshal(map[string]any{"signals": sigs})
	}
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "stackwatch/1.0")
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("webhook %d answered %s", w.ID, resp.Status)
	}
	return nil
}

// SlackText formats signals as a Slack mrkdwn message.
func SlackText(sigs []store.Signal) string {
	var b strings.Builder
	fmt.Fprintf(&b, "*%d new signal%s from Stackwatch*\n", len(sigs), plural(len(sigs)))
	for i, g := range sigs {
		if i == 20 {
			fmt.Fprintf(&b, "_…and %d more in the dashboard_\n", len(sigs)-20)
			break
		}
		// Everything here came off a job board: escape it so a department
		// called "<!channel>" cannot ping the whole channel.
		line := fmt.Sprintf("• *%s*: %s", escape(g.CompanyName), escape(Describe(g)))
		if strings.HasPrefix(g.JobURL, "https://") || strings.HasPrefix(g.JobURL, "http://") {
			line += fmt.Sprintf(" (<%s|%s>)", escape(g.JobURL), escape(g.JobTitle))
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

// Describe says what a signal means in one short phrase.
func Describe(g store.Signal) string {
	switch g.Kind {
	case "new_tech":
		return "started mentioning " + g.Label
	case "role":
		return "hiring: " + g.Label
	case "growth":
		return g.Evidence
	default:
		return g.Label
	}
}

func escape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "|", "¦")
	return r.Replace(s)
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
