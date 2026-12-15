package powerdns

import (
	"context"
	"errors"
	"testing"

	"github.com/miekg/dns"
)

func TestDNSPreview(t *testing.T) {
	var answer []dns.RR
	for _, raw := range []string{
		"example.org. 300 IN A 192.0.2.1",
		"example.org. 300 IN A 192.0.2.2",
		"example.org. 600 IN MX 10 mail.example.org.",
		`example.org. 120 IN TXT "first" "second"`,
		"www.example.org. 60 IN CNAME outside.test.",
		"outside.test. 60 IN A 192.0.2.3",
		"example.org. 60 IN NS old.test.",
	} {
		rr, err := dns.NewRR(raw)
		if err != nil {
			t.Fatal(err)
		}
		answer = append(answer, rr)
	}
	preview, err := discover(t.Context(), "example.org", func(_ context.Context, host string, typ uint16) (*dns.Msg, error) {
		if host == "smtp.example.org." {
			return nil, context.DeadlineExceeded
		}
		return &dns.Msg{Answer: answer}, nil
	})
	if err != nil || !preview.Partial || len(preview.Sets) != 4 {
		t.Fatal(preview, err)
	}
	for i, want := range []string{"192.0.2.1", "10 mail.example.org.", `"first" "second"`, "outside.test."} {
		set := preview.Sets[i]
		if set.Records[0].Content != want {
			t.Fatal(set)
		}
	}
	if len(preview.Sets[0].Records) != 2 || preview.Sets[1].TTL != 600 {
		t.Fatal(preview)
	}
}

func TestDNSPreviewFailures(t *testing.T) {
	_, err := discover(t.Context(), "example.org", func(context.Context, string, uint16) (*dns.Msg, error) { return nil, errors.New("offline") })
	if err == nil {
		t.Fatal("failure reported as empty result")
	}
	preview, err := discover(t.Context(), "example.org", func(context.Context, string, uint16) (*dns.Msg, error) { return &dns.Msg{}, nil })
	if err != nil || preview.Partial || len(preview.Sets) != 0 {
		t.Fatal(preview, err)
	}
	for _, set := range []Set{{Name: "outside.test.", Type: "A"}, {Name: "example.org.", Type: "NS"}, {Name: "example.org.", Type: "SOA"}} {
		set.Records = []Record{{Content: "other.test."}}
		set.TTL = 300
		if new(Server).Create(t.Context(), "example.org", []string{"ns.test"}, set) == nil {
			t.Fatal(set)
		}
	}
}
