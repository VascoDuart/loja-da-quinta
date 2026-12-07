package password

import "testing"

func TestBreached(t *testing.T) {
	for pw, want := range map[string]bool{
		"password1234":            true,
		"QWERTYUIOP123":           true, // case is ignored
		"iloveyou123456":          true,
		"uma-palavra-passe-longa": false, // used by the users tests
		"troca-me-dev-local":      false, // local dev accounts
		"":                        false,
	} {
		if got := Breached(pw); got != want {
			t.Errorf("Breached(%q) = %v, want %v", pw, got, want)
		}
	}
	if n := len(breached()); n < 25_000 {
		t.Errorf("breached list has %d entries, expected about 30 000", n)
	}
}
