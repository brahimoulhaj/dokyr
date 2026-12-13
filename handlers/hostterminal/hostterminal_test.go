package hostterminal

import (
	"context"
	"testing"
)

func TestDisconnectClosesOnlySignedOutSession(t *testing.T) {
	first, stop := context.WithCancel(t.Context())
	defer stop()
	second, stopSecond := context.WithCancel(t.Context())
	defer stopSecond()
	other, stopOther := context.WithCancel(t.Context())
	defer stopOther()
	defer Track("one", stop)()
	defer Track("one", stopSecond)()
	defer Track("two", stopOther)()
	Disconnect("one")
	if first.Err() == nil || second.Err() == nil || other.Err() != nil {
		t.Fatal("expected only the two tabs in session one to close")
	}
}
