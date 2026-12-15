package mcpapi

import (
	"app/internal/mail"
	"testing"
)

func TestAutoPublishRequiresBothSelectors(t *testing.T) {
	records := mail.ParseZone("a._domainkey.shop.test. IN TXT \"v=DKIM1; p=A\"\nb._domainkey.shop.test. IN TXT \"v=DKIM1; p=B\"")
	if len(records) != 2 || !hasDKIMKeys("shop.test", records) || hasDKIMKeys("other.test", records) || hasDKIMKeys("shop.test", records[:1]) || hasDKIMKeys("shop.test", []mail.Record{records[0], records[0]}) {
		t.Fatal(records)
	}
}
