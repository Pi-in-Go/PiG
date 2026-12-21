package signin

import "regexp"

type uaMatcher struct {
	re   *regexp.Regexp
	name string
}

// BROWSERS matches upstream apps/p4/plugins/sign-in/browser-label.ts:7-14
// (first match wins: Edge/Opera also say Chrome; Chrome says Safari).
var uaBrowsers = []uaMatcher{
	{regexp.MustCompile(`\bEdg(e|A|iOS)?/`), "Edge"},
	{regexp.MustCompile(`\bOPR/|\bOpera\b`), "Opera"},
	{regexp.MustCompile(`\bSamsungBrowser/`), "Samsung Internet"},
	{regexp.MustCompile(`\bFirefox/|\bFxiOS/`), "Firefox"},
	{regexp.MustCompile(`\bCriOS/|\bChrome/`), "Chrome"},
	{regexp.MustCompile(`\bSafari/`), "Safari"},
}

// SYSTEMS matches upstream apps/p4/plugins/sign-in/browser-label.ts:17-25
// (first match wins: Android says Linux; iPhone says Mac OS X).
var uaSystems = []uaMatcher{
	{regexp.MustCompile(`\bAndroid\b`), "Android"},
	{regexp.MustCompile(`\biPhone\b`), "iPhone"},
	{regexp.MustCompile(`\biPad\b`), "iPad"},
	{regexp.MustCompile(`\bCrOS\b`), "ChromeOS"},
	{regexp.MustCompile(`\bMac OS X\b|\bMacintosh\b`), "Mac"},
	{regexp.MustCompile(`\bWindows\b`), "Windows"},
	{regexp.MustCompile(`\bLinux\b`), "Linux"},
}

// BrowserLabel parses a User-Agent header into "<Browser> · <System>",
// either alone when only one matches, or "" when neither matches.
// Upstream: apps/p4/plugins/sign-in/browser-label.ts:28-33.
func BrowserLabel(userAgent string) string {
	if userAgent == "" {
		return ""
	}
	var browser, system string
	for _, m := range uaBrowsers {
		if m.re.MatchString(userAgent) {
			browser = m.name
			break
		}
	}
	for _, m := range uaSystems {
		if m.re.MatchString(userAgent) {
			system = m.name
			break
		}
	}
	if browser != "" && system != "" {
		return browser + " · " + system
	}
	if browser != "" {
		return browser
	}
	return system
}
