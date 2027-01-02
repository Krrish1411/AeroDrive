package api

import (
	"strconv"
	"strings"
)

// compareSemver returns -1 if current < latest, 0 if equal, and +1 if current > latest.
func compareSemver(current, latest string) int {
	cmaj, cmin, cpat, cpre := parseSemver(current)
	lmaj, lmin, lpat, lpre := parseSemver(latest)
	for _, pair := range [][2]int{{cmaj, lmaj}, {cmin, lmin}, {cpat, lpat}} {
		if pair[0] < pair[1] {
			return -1
		}
		if pair[0] > pair[1] {
			return 1
		}
	}
	if cpre == lpre {
		return 0
	}
	if cpre == "" {
		return 1
	}
	if lpre == "" {
		return -1
	}
	return comparePrerelease(cpre, lpre)
}

func parseSemver(v string) (major, minor, patch int, pre string) {
	s := strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) > 0 {
		major, _ = strconv.Atoi(parts[0])
	}
	if len(parts) > 1 {
		minor, _ = strconv.Atoi(parts[1])
	}
	if len(parts) > 2 {
		patch, _ = strconv.Atoi(parts[2])
	}
	return major, minor, patch, pre
}

func splitAlphaNum(s string) (prefix string, num int, hasNum bool) {
	i := len(s)
	for i > 0 && s[i-1] >= '0' && s[i-1] <= '9' {
		i--
	}
	if i == len(s) {
		return s, 0, false
	}
	n, err := strconv.Atoi(s[i:])
	if err != nil {
		return s, 0, false
	}
	return s[:i], n, true
}

func comparePrerelease(a, b string) int {
	pa := strings.Split(a, ".")
	pb := strings.Split(b, ".")
	n := min(len(pa), len(pb))
	for i := 0; i < n; i++ {
		if pa[i] == pb[i] {
			continue
		}
		preA, numA, hasA := splitAlphaNum(pa[i])
		preB, numB, hasB := splitAlphaNum(pb[i])
		if hasA && hasB && strings.EqualFold(preA, preB) {
			if numA < numB {
				return -1
			}
			if numA > numB {
				return 1
			}
			continue
		}
		if pa[i] < pb[i] {
			return -1
		}
		return 1
	}
	if len(pa) < len(pb) {
		return -1
	}
	if len(pa) > len(pb) {
		return 1
	}
	return 0
}
