package key

import "testing"

func TestRoundTrip(t *testing.T) {
	var k Key
	k.Secret[0], k.Fingerprint[31] = 7, 9
	got, err := Parse(" " + k.String() + "\n")
	if err != nil || got != k {
		t.Fatal(got, err)
	}
	if _, err := Parse(k.String()[:20]); err == nil {
		t.Fatal("short key accepted")
	}
}
