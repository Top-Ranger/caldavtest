package groups

import "testing"

func TestStrictBoundaryFixturesParse(t *testing.T) {
	for _, version := range []string{"3.0", "4.0"} {
		fixtures := strictBoundaryFixtures(version, func(name string) string { return "3df403f4-5924-4bb7-b077-3c711d9eb34b" })
		want := 6
		if version == "4.0" {
			want = 8
		}
		if len(fixtures) != want {
			t.Errorf("vCard %s fixture count = %d, want %d", version, len(fixtures), want)
		}
		for _, fixture := range fixtures {
			document, err := strictBoundaryParseDocument(fixture.body, version)
			if err != nil {
				t.Errorf("%s: %v", fixture.name, err)
				continue
			}
			if len(document.properties) == 0 {
				t.Errorf("%s has no properties", fixture.name)
			}
		}
	}
}
