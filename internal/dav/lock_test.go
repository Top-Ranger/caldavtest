package dav

import "testing"

func TestLockToken(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`<D:prop xmlns:D="DAV:"><D:lockdiscovery><D:activelock><D:locktoken><D:href>urn:uuid:abc-123</D:href></D:locktoken></D:activelock></D:lockdiscovery></D:prop>`, "urn:uuid:abc-123"},
		{`<locktoken><href> opaquelocktoken:1f-2 </href></locktoken>`, "opaquelocktoken:1f-2"},
		{`<x/>`, ""},
	} {
		if got := LockToken([]byte(tc.in)); got != tc.want {
			t.Errorf("got %q want %q", got, tc.want)
		}
	}
}
