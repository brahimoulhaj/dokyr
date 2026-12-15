package powerdns

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
)

// Query a public resolver so local overrides and private DNS never become
// public records. Only return answers owned by the exact requested name.
func lookupPublic(ctx context.Context, host string, typ uint16) (*dns.Msg, error) {
	q := new(dns.Msg).SetQuestion(host, typ)
	q.Id = 0
	wire, err := q.Pack()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://cloudflare-dns.com/dns-query?dns="+base64.RawURLEncoding.EncodeToString(wire), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/dns-message")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errors.New("DNS resolver unavailable")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65536))
	if err != nil {
		return nil, err
	}
	var msg dns.Msg
	if err := msg.Unpack(data); err != nil {
		return nil, err
	}
	if !msg.Response || msg.Truncated || len(msg.Question) != 1 || msg.Question[0] != q.Question[0] || (msg.Rcode != dns.RcodeSuccess && msg.Rcode != dns.RcodeNameError) {
		return nil, errors.New("incomplete DNS response")
	}
	return &msg, nil
}

type Preview struct {
	Sets    []Set `json:"rrsets"`
	Partial bool  `json:"partial"`
}

func Discover(ctx context.Context, name string) (Preview, error) {
	return discover(ctx, name, lookupPublic)
}

func discover(ctx context.Context, name string, lookup func(context.Context, string, uint16) (*dns.Msg, error)) (Preview, error) {
	if !Valid(name) {
		return Preview{}, errors.New("invalid domain")
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	var queries []dns.Question
	add := func(prefix string, types ...uint16) {
		host := prefix + name + "."
		if len(host) > 254 {
			return
		}
		for _, typ := range types {
			queries = append(queries, dns.Question{Name: host, Qtype: typ})
		}
	}
	add("", dns.TypeA, dns.TypeAAAA, dns.TypeMX, dns.TypeTXT, dns.TypeCAA)
	for _, prefix := range []string{"www.", "mail.", "smtp.", "imap.", "autodiscover.", "autoconfig.", "api.", "app."} {
		add(prefix, dns.TypeA, dns.TypeAAAA, dns.TypeCNAME)
	}
	for _, prefix := range []string{"_dmarc.", "_mta-sts.", "_smtp._tls.", "default._domainkey.", "selector1._domainkey.", "selector2._domainkey."} {
		add(prefix, dns.TypeTXT, dns.TypeCNAME)
	}
	add("_autodiscover._tcp.", dns.TypeSRV)
	results := make([]Set, len(queries))
	var wg sync.WaitGroup
	limit := make(chan struct{}, 6)
	for i, q := range queries {
		limit <- struct{}{}
		wg.Go(func() {
			defer func() { <-limit }()
			msg, err := lookup(ctx, q.Name, q.Qtype)
			if err != nil {
				return
			}
			set := Set{Name: q.Name, Type: dns.TypeToString[q.Qtype]}
			for _, rr := range msg.Answer {
				h := rr.Header()
				if h.Rrtype != q.Qtype || h.Class != dns.ClassINET || !strings.EqualFold(h.Name, q.Name) {
					continue
				}
				set.TTL = max(1, int(min(h.Ttl, 2147483647)))
				set.Records = append(set.Records, Record{Content: strings.TrimPrefix(rr.String(), h.String())})
			}
			results[i] = set
		})
	}
	wg.Wait()
	out := Preview{Sets: []Set{}}
	failures := 0
	for _, set := range results {
		if set.Name == "" {
			failures++
		} else if len(set.Records) > 0 {
			out.Sets = append(out.Sets, set)
		}
	}
	if failures == len(queries) {
		return Preview{}, errors.New("DNS lookup failed. Retry or turn off import")
	}
	out.Partial = failures > 0
	return out, nil
}
