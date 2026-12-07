package password

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"strings"
	"sync"
)

// breachedGz is a list of passwords that appeared in public breaches (ASVS
// 2.1.7). Source: SecLists (MIT), Passwords/Common-Credentials/
// Pwdb_top-1000000.txt at commit 12274c98fdebe98c7a7284914436a472ed469aed,
// keeping only the entries the policy would otherwise accept (12 to 128
// characters), lowercased and deduplicated:
//
//	awk 'length($0)>=12 && length($0)<=128' Pwdb_top-1000000.txt | tr -d '\r' |
//	  tr '[:upper:]' '[:lower:]' | LC_ALL=C sort -u | gzip -9 -n > breached.txt.gz
//
// The check runs locally: no password, hash or prefix leaves the API.
//
//go:embed breached.txt.gz
var breachedGz []byte

// breached is loaded on first use (about 30 000 entries).
var breached = sync.OnceValue(func() map[string]struct{} {
	zr, err := gzip.NewReader(bytes.NewReader(breachedGz))
	if err != nil {
		panic("password: embedded breached list is corrupt: " + err.Error())
	}
	set := make(map[string]struct{}, 32_000)
	sc := bufio.NewScanner(zr)
	for sc.Scan() {
		if line := sc.Text(); line != "" {
			set[strings.ToLower(line)] = struct{}{}
		}
	}
	if err := sc.Err(); err != nil {
		panic("password: embedded breached list is corrupt: " + err.Error())
	}
	return set
})

// Breached reports whether pw is on the list of breached passwords. The
// comparison ignores case, so "Password12345" counts as "password12345".
func Breached(pw string) bool {
	_, ok := breached()[strings.ToLower(pw)]
	return ok
}
