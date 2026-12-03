package updater

import "testing"

func TestParseAndCompareVersion(t *testing.T) {
	v1, err := ParseVersion("1.6.7")
	if err != nil || v1.String() != "1.6.7" || v1.IsDev() {
		t.Fatalf("ParseVersion(1.6.7) = %v, %v", v1, err)
	}
	v2, err := ParseVersion(" v1.6.8 ")
	if err != nil || v2.String() != "1.6.8" {
		t.Fatalf("ParseVersion(v1.6.8) = %v, %v", v2, err)
	}
	if v1.Compare(v2) != -1 || v2.Compare(v1) != 1 || v1.Compare(v1) != 0 {
		t.Fatalf("unexpected Compare results for %v vs %v", v1, v2)
	}
	vMajor, _ := ParseVersion("2.0.0")
	vMinor, _ := ParseVersion("1.7.0")
	if vMinor.Compare(v2) != 1 || vMajor.Compare(vMinor) != 1 {
		t.Fatalf("major/minor comparison failed")
	}
	dev, err := ParseVersion("0.0.0")
	if err != nil || !dev.IsDev() {
		t.Fatalf("0.0.0 should be dev: %v, %v", dev, err)
	}
	for _, bad := range []string{"", "1.6", "1.6.7.0", "v1.6.7-beta", "-1.0.0", "+1.0.0", "1.a.0", "V1.0.0"} {
		if _, err := ParseVersion(bad); err == nil {
			t.Errorf("ParseVersion(%q) unexpectedly succeeded", bad)
		}
	}
}
