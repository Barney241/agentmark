package websession

import "strings"

type uaMarker struct {
	marker string
	name   string
}

var browserFamilies = []uaMarker{
	{"Edg/", "Edge"}, {"EdgiOS/", "Edge"}, {"OPR/", "Opera"}, {"Firefox/", "Firefox"}, {"FxiOS/", "Firefox"},
	{"Chromium/", "Chromium"}, {"CriOS/", "Chrome"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"},
}

var operatingSystems = []uaMarker{
	{"iPhone", "iOS"}, {"iPad", "iPadOS"}, {"Android", "Android"}, {"CrOS", "ChromeOS"},
	{"Mac OS X", "macOS"}, {"Windows", "Windows"}, {"Linux", "Linux"},
}

const unknownBrowser = "an unrecognised browser"

func browserLabel(userAgent string) string {
	family := firstMarker(userAgent, browserFamilies)
	system := firstMarker(userAgent, operatingSystems)
	switch {
	case family == "" && system == "":
		return unknownBrowser
	case family == "":
		return "a browser on " + system
	case system == "":
		return family
	}
	return family + " on " + system
}

func firstMarker(userAgent string, markers []uaMarker) string {
	for _, m := range markers {
		if strings.Contains(userAgent, m.marker) {
			return m.name
		}
	}
	return ""
}
