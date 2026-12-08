package store

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"panel/internal/secret"
)

func TestMailServerSettingsSealed(t *testing.T) {
	s, ctx := open(t), context.Background()
	box, err := secret.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UseSecrets(ctx, box); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetMailServer(ctx); err != nil || got.Enabled {
		t.Fatalf("%+v %v", got, err)
	}
	in := MailServerSettings{Enabled: true, Status: MailReady, Hostname: "mail.example.com", AdminUser: "admin@mail.example.com",
		AdminSecret: "adm1n-s3cret", RecoverySecret: "rec0very",
		Relay: MailRelay{Host: "smtp-relay.brevo.com", Port: 587, Username: "me", Password: "r3lay-pw"}}
	if err := s.SetMailServer(ctx, in); err != nil {
		t.Fatal(err)
	}
	raw, _, _ := s.GetSetting(ctx, settingMailServer)
	if strings.Contains(raw, "s3cret") || strings.Contains(raw, "rec0very") || strings.Contains(raw, "r3lay-pw") {
		t.Fatalf("secrets stored in clear: %s", raw)
	}
	if got, err := s.GetMailServer(ctx); err != nil || got != in {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestMailDomainsAndAccounts(t *testing.T) {
	s := open(t)
	acme := WithOrg(context.Background(), "org-acme")
	other := WithOrg(context.Background(), "org-other")
	d, err := s.CreateMailDomain(acme, "shop.ma", "c", false)
	if err != nil || d.OrgID != "org-acme" {
		t.Fatalf("%+v %v", d, err)
	}
	if _, err := s.CreateMailDomain(other, "shop.ma", "x", false); !errors.Is(err, ErrConflict) {
		t.Fatalf("same name in another org: %v", err)
	}
	if list, _ := s.ListMailDomains(other); len(list) != 0 {
		t.Fatalf("other org sees %v", list)
	}
	a, err := s.CreateMailAccount(acme, d.ID, MailAccountInput{LocalPart: "anna", DisplayName: "Anna", QuotaMB: 1024, Aliases: []string{"contact"}}, "acc1")
	if err != nil {
		t.Fatal(err)
	}
	if a.Address != "anna@shop.ma" || a.Kind != MailPerson || a.OrgID != "org-acme" || len(a.Aliases) != 1 {
		t.Fatalf("%+v", a)
	}
	if _, err := s.CreateMailAccount(acme, d.ID, MailAccountInput{LocalPart: "anna"}, "acc2"); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate: %v", err)
	}
	if org, err := s.OrgOf(acme, KindMailAccount, a.ID); err != nil || org != "org-acme" {
		t.Fatalf("%q %v", org, err)
	}
	if org, err := s.OrgOf(acme, KindMailDomain, d.ID); err != nil || org != "org-acme" {
		t.Fatalf("%q %v", org, err)
	}
	if list, _ := s.ListMailAccounts(other, ""); len(list) != 0 {
		t.Fatalf("other org sees %v", list)
	}
	if list, _ := s.ListMailAccounts(acme, d.ID); len(list) != 1 {
		t.Fatalf("%v", list)
	}
	a, err = s.UpdateMailAccount(acme, a.ID, MailAccountInput{DisplayName: "Anna B", QuotaMB: 0, Aliases: nil})
	if err != nil || a.DisplayName != "Anna B" || len(a.Aliases) != 0 {
		t.Fatalf("%+v %v", a, err)
	}
	if got, _ := s.GetMailDomain(acme, d.ID); got.Accounts != 1 {
		t.Fatalf("accounts = %d", got.Accounts)
	}
	if err := s.DeleteMailDomain(acme, d.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("domain with a mailbox: %v", err)
	}
	if err := s.DeleteMailAccount(acme, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteMailDomain(acme, d.ID); err != nil {
		t.Fatal(err)
	}
}

func TestForgetStaleMailDomain(t *testing.T) {
	s := open(t)
	acme := WithOrg(context.Background(), "org-acme")
	d, err := s.CreateMailDomain(acme, "brand.ma", "", false)
	if err != nil || !d.Pending {
		t.Fatalf("%+v %v", d, err)
	}
	if gone, err := s.ForgetStaleMailDomain(acme, "brand.ma", time.Now().Add(-time.Hour)); err != nil || gone {
		t.Fatalf("fresh pending domain forgotten: %v %v", gone, err)
	}
	if gone, err := s.ForgetStaleMailDomain(acme, "brand.ma", time.Now().Add(time.Hour)); err != nil || !gone {
		t.Fatalf("stale pending domain kept: %v %v", gone, err)
	}
	d, _ = s.CreateMailDomain(acme, "shop.ma", "", false)
	if d, err = s.VerifyMailDomain(acme, d.ID, "s1"); err != nil || d.Pending || d.VerifiedAt == "" {
		t.Fatalf("%+v %v", d, err)
	}
	if gone, _ := s.ForgetStaleMailDomain(acme, "shop.ma", time.Now().Add(time.Hour)); gone {
		t.Fatal("a proven domain was forgotten")
	}
}
