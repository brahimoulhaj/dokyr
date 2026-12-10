package mail

import (
	"bufio"
	"strconv"
	"strings"
)

// Record is one DNS record a domain needs for mail, as the server lists it.
type Record struct {
	Name     string `json:"name"`  // fully qualified, no trailing dot
	Type     string `json:"type"`  // MX, TXT, CNAME, SRV
	Value    string `json:"value"` // as it goes in a DNS panel: TXT unquoted and joined, no trailing dot
	Priority int    `json:"priority,omitempty"`
	Purpose  string `json:"purpose"`  // mx, spf, dkim, dmarc, or a client/reporting helper
	Required bool   `json:"required"` // needed to receive mail and be trusted; the rest helps clients and reports
}

// ParseZone reads the records of Stalwart's dnsZoneFile (one record per line, a TXT value
// may span lines in parentheses as several quoted strings).
func ParseZone(zone string) []Record {
	var out []Record
	sc := bufio.NewScanner(strings.NewReader(zone))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	var pending string
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, ";") {
			continue
		}
		if pending != "" {
			pending += " " + line
			if !strings.Contains(line, ")") {
				continue
			}
			line, pending = pending, ""
		} else if strings.Contains(line, "(") && !strings.Contains(line, ")") {
			pending = line
			continue
		}
		if r, ok := parseLine(line); ok {
			out = append(out, r)
		}
	}
	return out
}

func parseLine(line string) (Record, bool) {
	line = strings.NewReplacer("(", " ", ")", " ").Replace(line)
	name, rest, ok := strings.Cut(line, " ")
	if !ok {
		return Record{}, false
	}
	fields := strings.Fields(rest)
	// [ttl] [IN] TYPE data…
	i := 0
	if i < len(fields) {
		if _, err := strconv.Atoi(fields[i]); err == nil {
			i++
		}
	}
	if i < len(fields) && strings.EqualFold(fields[i], "IN") {
		i++
	}
	if i >= len(fields) {
		return Record{}, false
	}
	typ := strings.ToUpper(fields[i])
	_, data, _ := strings.Cut(rest, fields[i]+" ")
	data = strings.TrimSpace(data)
	r := Record{Name: strings.TrimSuffix(strings.ToLower(name), "."), Type: typ}
	switch typ {
	case "TXT":
		r.Value = joinQuoted(data)
	case "MX":
		f := strings.Fields(data)
		if len(f) != 2 {
			return Record{}, false
		}
		r.Priority, _ = strconv.Atoi(f[0])
		r.Value = strings.TrimSuffix(f[1], ".")
	default:
		r.Value = strings.TrimSuffix(strings.Join(strings.Fields(data), " "), ".")
	}
	r.Purpose, r.Required = purpose(r)
	return r, true
}

// joinQuoted turns `"a" "b"` into ab, as a TXT record's strings are read.
func joinQuoted(data string) string {
	var b strings.Builder
	in, esc := false, false
	for _, c := range data {
		switch {
		case esc:
			b.WriteRune(c)
			esc = false
		case in && c == '\\':
			esc = true
		case c == '"':
			in = !in
		case in:
			b.WriteRune(c)
		}
	}
	return b.String()
}

func purpose(r Record) (string, bool) {
	first, _, _ := strings.Cut(r.Name, ".")
	switch {
	case r.Type == "MX":
		return "mx", true
	case r.Type == "TXT" && strings.HasPrefix(r.Value, "v=spf1"):
		return "spf", true
	case r.Type == "TXT" && strings.Contains(r.Name, "._domainkey."):
		return "dkim", true
	case r.Type == "TXT" && first == "_dmarc":
		return "dmarc", true
	case first == "mta-sts" || first == "_mta-sts":
		return "mta-sts", false
	case first == "_smtp":
		return "tls-rpt", false
	case r.Type == "SRV":
		return "discovery", false
	default:
		return "autoconfig", false
	}
}

// Served says whether the panel backs a record up, so it is worth publishing. Stalwart's
// zone file also lists what its own web listener would answer (MTA-STS policy, client
// autoconfig, CalDAV/CardDAV/JMAP, POP3) and TLSA records; the panel routes none of that
// web traffic to the server and does not publish POP3, and a TLSA record pins a
// certificate that Caddy renews every couple of months, so mail breaks for DANE senders
// when it goes stale. Left out: TLSA, mta-sts, autoconfig and SRV records other than
// IMAP and submission.
func Served(r Record) bool {
	switch {
	case r.Required:
		return true
	case r.Purpose == "tls-rpt":
		return true
	case r.Type == "SRV":
		first, _, _ := strings.Cut(r.Name, ".")
		return first == "_imaps" || first == "_submissions"
	default:
		return false
	}
}

// SPFCovers says whether an SPF record found in DNS allows at least what the wanted one
// does, so "v=spf1 +a +mx ip4:… -all" counts for "v=spf1 mx -all". The ending (-all, ~all)
// must be the same.
func SPFCovers(found, want string) bool {
	norm := func(s string) map[string]bool {
		set := map[string]bool{}
		for _, t := range strings.Fields(strings.ToLower(s)) {
			set[strings.TrimPrefix(t, "+")] = true
		}
		return set
	}
	have := norm(found)
	if !have["v=spf1"] {
		return false
	}
	for t := range norm(want) {
		if !have[t] {
			return false
		}
	}
	return true
}
