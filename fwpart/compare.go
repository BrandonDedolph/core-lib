package fwpart

import (
	"regexp"
	"strings"
)

// describeRE is a `git describe` build: vX.Y.Z-N-g<hash>, N commits past
// the tag vX.Y.Z.
var describeRE = regexp.MustCompile(`^v\d+\.\d+\.\d+-(\d+)-g[0-9a-f]+`)

// CompareVersionText orders installed firmware against a release tag. text
// is VersionText's "v0.4.1 (build v0.4.1-9-gb2dac80)" (a bare "v0.4.1" will
// do). <0: the release is newer. 0: the same. >0: the iPod is ahead of it.
//
// Not a string compare. A build made from a commit past its tag carries
// that tag's X.Y.Z and is NEWER than the release; offering the release as
// an update would put the iPod backwards. A pre-release label on the same
// X.Y.Z ("v0.4.1-rc1") is older. Firmware with no readable version (before
// v0.1.3) is older than any release, as it always was.
func CompareVersionText(text, tag string) int {
	have := versionTag(text)
	pi, oki := parseXYZ(have)
	pr, okr := parseXYZ(tag)
	switch {
	case have == "":
		return -1
	case !oki || !okr:
		if have == tag {
			return 0
		}
		return -1
	}
	for i := range pi {
		if pi[i] != pr[i] {
			if pi[i] < pr[i] {
				return -1
			}
			return 1
		}
	}
	if m := describeRE.FindStringSubmatch(versionBuild(text)); m != nil && m[1] != "0" {
		return 1
	}
	if have == tag || !strings.Contains(strings.TrimPrefix(have, "v"), "-") {
		return 0
	}
	if strings.Contains(strings.TrimPrefix(tag, "v"), "-") {
		return 0 // two labels on one X.Y.Z: not ours to order
	}
	return -1 // vX.Y.Z-label comes before vX.Y.Z
}

// versionTag is the "v0.4.1" that starts the text, or "".
func versionTag(text string) string {
	tag, _, _ := strings.Cut(strings.TrimSpace(text), " ")
	if strings.HasPrefix(tag, "v") {
		return tag
	}
	return ""
}

// versionBuild is the build out of "v0.4.1 (build v0.4.1-9-gb2dac80…)".
func versionBuild(text string) string {
	_, rest, ok := strings.Cut(text, "(build ")
	if !ok {
		return ""
	}
	if i := strings.IndexAny(rest, ";)"); i >= 0 {
		rest = rest[:i]
	}
	return strings.TrimSpace(rest)
}

// parseXYZ reads vX.Y.Z, each part's leading digits ("1-rc1" is 1).
func parseXYZ(t string) ([3]int, bool) {
	var v [3]int
	parts := strings.SplitN(strings.TrimPrefix(t, "v"), ".", 3)
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		if p == "" || p[0] < '0' || p[0] > '9' {
			return v, false
		}
		n := 0
		for _, c := range p {
			if c < '0' || c > '9' {
				break
			}
			n = n*10 + int(c-'0')
		}
		v[i] = n
	}
	return v, true
}
