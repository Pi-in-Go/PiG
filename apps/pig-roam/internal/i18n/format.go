package i18n

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

type localeProfile struct {
	locale      string
	shortMonths [12]string
	weekdays    [7]string
	decSep      string
	groupSep    string
	listSep     string
	listPair    string
	listLast    string
	unitListSep string
	// currency format template: %s is formatted amount
	usdFmt string
	// percent format template: %s is formatted percentage number
	pctFmt string
	// compact suffixes for thousand / million / billion
	compactK string
	compactM string
	compactB string
	// duration units
	durMs   string
	durSec  string
	durMin  string
	durJoin string
	// lifetime unit formatters (singular, plural)
	hourSing, hourPlur string
	minSing, minPlur   string
	secSing, secPlur   string
	// date/time formatting style
	cjkDate bool
	hour12  bool
	// day format: "DM" (3. Nov.), "MD" (Nov 3), "DE" (3 nov), "FR" (3 nov.)
	dateOrder string
	// custom transcript helpers
	shortTokensSep string // e.g. "\u00a0Tsd." for de
	shortDollarFmt string // for de: "%s\u00a0Tsd.\u00a0$"
}

var localeProfiles = map[string]localeProfile{
	"de": {
		locale:         "de",
		shortMonths:    [12]string{"Jan.", "Feb.", "März", "Apr.", "Mai", "Juni", "Juli", "Aug.", "Sept.", "Okt.", "Nov.", "Dez."},
		weekdays:       [7]string{"Sonntag", "Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag"},
		decSep:         ",",
		groupSep:       ".",
		listSep:        ", ",
		listPair:       " und ",
		listLast:       " und ",
		unitListSep:    ", ",
		usdFmt:         "%s\u00a0$",
		pctFmt:         "%s\u00a0%%",
		compactK:       "\u00a0Tsd.",
		compactM:       "\u00a0Mio.",
		compactB:       "\u00a0Mrd.",
		durMs:          "%s ms",
		durSec:         "%s s",
		durMin:         "%s min",
		durJoin:        " ",
		hourSing:       "%s Stunde",
		hourPlur:       "%s Stunden",
		minSing:        "%s Minute",
		minPlur:        "%s Minuten",
		secSing:        "%s Sekunde",
		secPlur:        "%s Sekunden",
		dateOrder:      "DE",
		shortTokensSep: "\u00a0Tsd.",
		shortDollarFmt: "%s\u00a0Tsd.\u00a0$",
	},
	"ja": {
		locale:      "ja",
		shortMonths: [12]string{"1月", "2月", "3月", "4月", "5月", "6月", "7月", "8月", "9月", "10月", "11月", "12月"},
		weekdays:    [7]string{"日曜日", "月曜日", "火曜日", "水曜日", "木曜日", "金曜日", "土曜日"},
		decSep:      ".",
		groupSep:    ",",
		listSep:     "、",
		listPair:    "、",
		listLast:    "、",
		unitListSep: "、",
		usdFmt:      "$%s",
		pctFmt:      "%s%%",
		compactK:    "千",
		compactM:    "万",
		compactB:    "億",
		durMs:       "%s ms",
		durSec:      "%s秒",
		durMin:      "%s分",
		durJoin:     "",
		hourSing:    "%s時間",
		hourPlur:    "%s時間",
		minSing:     "%s分",
		minPlur:     "%s分",
		secSing:     "%s秒",
		secPlur:     "%s秒",
		cjkDate:     true,
		dateOrder:   "CJK",
	},
	"zh-Hans": {
		locale:      "zh-Hans",
		shortMonths: [12]string{"1月", "2月", "3月", "4月", "5月", "6月", "7月", "8月", "9月", "10月", "11月", "12月"},
		weekdays:    [7]string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"},
		decSep:      ".",
		groupSep:    ",",
		listSep:     "、",
		listPair:    "和",
		listLast:    "和",
		unitListSep: "、",
		usdFmt:      "US$%s",
		pctFmt:      "%s%%",
		compactK:    "千",
		compactM:    "万",
		compactB:    "亿",
		durMs:       "%s 毫秒",
		durSec:      "%s 秒",
		durMin:      "%s 分钟",
		durJoin:     " ",
		hourSing:    "%s 小时",
		hourPlur:    "%s 小时",
		minSing:     "%s 分钟",
		minPlur:     "%s 分钟",
		secSing:     "%s 秒",
		secPlur:     "%s 秒",
		cjkDate:     true,
		dateOrder:   "CJK",
	},
	"zh-Hant": {
		locale:      "zh-Hant",
		shortMonths: [12]string{"1月", "2月", "3月", "4月", "5月", "6月", "7月", "8月", "9月", "10月", "11月", "12月"},
		weekdays:    [7]string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"},
		decSep:      ".",
		groupSep:    ",",
		listSep:     "、",
		listPair:    "和",
		listLast:    "和",
		unitListSep: "、",
		usdFmt:      "US$%s",
		pctFmt:      "%s%%",
		compactK:    "千",
		compactM:    "萬",
		compactB:    "億",
		durMs:       "%s 毫秒",
		durSec:      "%s 秒",
		durMin:      "%s 分鐘",
		durJoin:     " ",
		hourSing:    "%s 小時",
		hourPlur:    "%s 小時",
		minSing:     "%s 分鐘",
		minPlur:     "%s 分鐘",
		secSing:     "%s 秒",
		secPlur:     "%s 秒",
		cjkDate:     true,
		dateOrder:   "CJK",
	},
	"ko": {
		locale:      "ko",
		shortMonths: [12]string{"1월", "2월", "3월", "4월", "5월", "6월", "7월", "8월", "9월", "10월", "11월", "12월"},
		weekdays:    [7]string{"일요일", "월요일", "화요일", "수요일", "목요일", "금요일", "토요일"},
		decSep:      ".",
		groupSep:    ",",
		listSep:     ", ",
		listPair:    " 및 ",
		listLast:    " 및 ",
		unitListSep: ", ",
		usdFmt:      "US$%s",
		pctFmt:      "%s%%",
		compactK:    "천",
		compactM:    "만",
		compactB:    "억",
		durMs:       "%sms",
		durSec:      "%s초",
		durMin:      "%s분",
		durJoin:     " ",
		hourSing:    "%s시간",
		hourPlur:    "%s시간",
		minSing:     "%s분",
		minPlur:     "%s분",
		secSing:     "%s초",
		secPlur:     "%s초",
		dateOrder:   "KO",
	},
	"es": {
		locale:      "es",
		shortMonths: [12]string{"ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sept", "oct", "nov", "dic"},
		weekdays:    [7]string{"domingo", "lunes", "martes", "miércoles", "jueves", "viernes", "sábado"},
		decSep:      ",",
		groupSep:    ".",
		listSep:     ", ",
		listPair:    " y ",
		listLast:    " y ",
		unitListSep: ", ",
		usdFmt:      "%s\u00a0US$",
		pctFmt:      "%s\u00a0%%",
		compactK:    "\u00a0mil",
		compactM:    "\u00a0M",
		compactB:    "\u00a0mil\u00a0M",
		durMs:       "%s ms",
		durSec:      "%s s",
		durMin:      "%s min",
		durJoin:     " ",
		hourSing:    "%s hora",
		hourPlur:    "%s horas",
		minSing:     "%s minuto",
		minPlur:     "%s minutos",
		secSing:     "%s segundo",
		secPlur:     "%s segundos",
		dateOrder:   "ES",
	},
	"fr": {
		locale:      "fr",
		shortMonths: [12]string{"janv.", "févr.", "mars", "avr.", "mai", "juin", "juil.", "août", "sept.", "oct.", "nov.", "déc."},
		weekdays:    [7]string{"dimanche", "lundi", "mardi", "mercredi", "jeudi", "vendredi", "samedi"},
		decSep:      ",",
		groupSep:    "\u202f",
		listSep:     ", ",
		listPair:    " et ",
		listLast:    " et ",
		unitListSep: ", ",
		usdFmt:      "%s\u00a0$US",
		pctFmt:      "%s\u00a0%%",
		compactK:    "\u00a0k",
		compactM:    "\u00a0M",
		compactB:    "\u00a0Md",
		durMs:       "%s ms",
		durSec:      "%s s",
		durMin:      "%s min",
		durJoin:     " ",
		hourSing:    "%s heure",
		hourPlur:    "%s heures",
		minSing:     "%s minute",
		minPlur:     "%s minutes",
		secSing:     "%s seconde",
		secPlur:     "%s secondes",
		dateOrder:   "FR",
	},
}

func profileFor(locale string) localeProfile {
	if p, ok := localeProfiles[locale]; ok {
		return p
	}
	return localeProfiles["de"]
}

func isLatinOrDigit(r rune) bool {
	return unicode.Is(unicode.Latin, r) || unicode.Is(unicode.Nd, r)
}

// afterHan adds a half-width space before value when it starts with a Latin letter or digit.
// Upstream: apps/p4/plugins/translations/catalogs/zh-Hans/spacing.ts.
func afterHan(value string) string {
	if value == "" {
		return value
	}
	r, _ := utf8.DecodeRuneInString(value)
	if isLatinOrDigit(r) {
		return " " + value
	}
	return value
}

// beforeHan adds a half-width space after value when it ends with a Latin letter or digit.
func beforeHan(value string) string {
	if value == "" {
		return value
	}
	r, _ := utf8.DecodeLastRuneInString(value)
	if isLatinOrDigit(r) {
		return value + " "
	}
	return value
}

// spaced places half-width spaces around value where its edges are Latin letters or digits.
func spaced(value string) string {
	return beforeHan(afterHan(value))
}

func formatList(locale string, items []string) string {
	p := profileFor(locale)
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	case 2:
		return items[0] + p.listPair + items[1]
	default:
		return strings.Join(items[:len(items)-1], p.listSep) + p.listLast + items[len(items)-1]
	}
}

func formatUnitList(locale string, items []string) string {
	p := profileFor(locale)
	return strings.Join(items, p.unitListSep)
}

func groupInt(digits, sep string) string {
	n := len(digits)
	if n <= 3 || sep == "" {
		return digits
	}
	var out strings.Builder
	rem := n % 3
	if rem > 0 {
		out.WriteString(digits[:rem])
		if rem < n {
			out.WriteString(sep)
		}
	}
	for i := rem; i < n; i += 3 {
		out.WriteString(digits[i : i+3])
		if i+3 < n {
			out.WriteString(sep)
		}
	}
	return out.String()
}

func formatPlain(p localeProfile, val float64, minFrac, maxFrac int) string {
	neg := val < 0
	abs := math.Abs(val)
	if maxFrac < minFrac {
		maxFrac = minFrac
	}
	formatted := strconv.FormatFloat(abs, 'f', maxFrac, 64)
	intPart, fracPart, hasDot := strings.Cut(formatted, ".")
	if hasDot {
		for len(fracPart) > minFrac && strings.HasSuffix(fracPart, "0") {
			fracPart = fracPart[:len(fracPart)-1]
		}
	}
	grouped := groupInt(intPart, p.groupSep)
	var out strings.Builder
	if neg && (grouped != "0" || fracPart != "") {
		out.WriteByte('-')
	}
	out.WriteString(grouped)
	if fracPart != "" {
		out.WriteString(p.decSep)
		out.WriteString(fracPart)
	}
	return out.String()
}

func formatCompact(p localeProfile, val float64, maxFrac int) string {
	abs := math.Abs(val)
	if p.locale == "ja" || p.locale == "zh-Hans" || p.locale == "zh-Hant" || p.locale == "ko" {
		switch {
		case abs >= 100_000_000:
			return formatPlain(p, val/100_000_000, 0, maxFrac) + p.compactB
		case abs >= 10_000:
			return formatPlain(p, val/10_000, 0, maxFrac) + p.compactM
		case abs >= 1_000:
			return formatPlain(p, val/1_000, 0, maxFrac) + p.compactK
		default:
			return formatPlain(p, val, 0, maxFrac)
		}
	}
	switch {
	case abs >= 1_000_000_000:
		return formatPlain(p, val/1_000_000_000, 0, maxFrac) + p.compactB
	case abs >= 1_000_000:
		return formatPlain(p, val/1_000_000, 0, maxFrac) + p.compactM
	case abs >= 1_000:
		return formatPlain(p, val/1_000, 0, maxFrac) + p.compactK
	default:
		return formatPlain(p, val, 0, maxFrac)
	}
}

func formatSig(p localeProfile, val float64, sigDigits int) string {
	if val == 0 {
		return "0" + p.decSep + "00"
	}
	s := strconv.FormatFloat(val, 'g', sigDigits, 64)
	if !strings.ContainsAny(s, "eE") {
		if p.decSep != "." {
			s = strings.ReplaceAll(s, ".", p.decSep)
		}
		return s
	}
	return formatPlain(p, val, 2, 4)
}

func formatNumber(lang *surfaces.Language, locale string, val float64, opt string) string {
	p := profileFor(locale)
	switch opt {
	case "":
		if lang != nil {
			if s, err := surfaces.FormatNumber(lang, val, nil); err == nil {
				return s
			}
		}
		return formatPlain(p, val, 0, 3)
	case "TOKENS", "COMPACT":
		return formatCompact(p, val, 1)
	case "THOUSANDS", "DOLLAR_THOUSANDS":
		return formatPlain(p, val, 0, 1)
	case "PERCENT":
		return fmt.Sprintf(p.pctFmt, formatPlain(p, val*100, 0, 0))
	case "DOLLARS":
		return fmt.Sprintf(p.usdFmt, formatPlain(p, val, 0, 0))
	case "DEBUG_DOLLARS":
		return fmt.Sprintf(p.usdFmt, formatPlain(p, val, 0, 4))
	case "KILODOLLARS":
		return fmt.Sprintf(p.usdFmt, formatCompact(p, val, 1))
	case "CENTS":
		return fmt.Sprintf(p.usdFmt, formatPlain(p, val, 2, 2))
	case "FRACTION":
		return fmt.Sprintf(p.usdFmt, formatSig(p, val, 2))
	case "HOURS":
		n := formatPlain(p, val, 0, 3)
		if val == 1 {
			return fmt.Sprintf(p.hourSing, n)
		}
		return fmt.Sprintf(p.hourPlur, n)
	case "MINUTES":
		n := formatPlain(p, val, 0, 3)
		if val == 1 {
			return fmt.Sprintf(p.minSing, n)
		}
		return fmt.Sprintf(p.minPlur, n)
	case "SECONDS":
		n := formatPlain(p, val, 0, 3)
		if val == 1 {
			return fmt.Sprintf(p.secSing, n)
		}
		return fmt.Sprintf(p.secPlur, n)
	default:
		return formatPlain(p, val, 0, 3)
	}
}

func localTimeFromMs(ms float64) time.Time {
	sec := int64(ms) / 1000
	nsec := (int64(ms) % 1000) * int64(time.Millisecond)
	return time.Unix(sec, nsec).In(time.Local)
}

func formatTime(locale string, atMs float64, opt string) string {
	p := profileFor(locale)
	t := localTimeFromMs(atMs)
	mon := p.shortMonths[t.Month()-1]
	day := t.Day()
	yr := t.Year()
	clock := t.Format("15:04")
	clockSec := t.Format("15:04:05")

	switch opt {
	case "CLOCK", "RESULT_TIME":
		return clock
	case "CLOCK_SEC":
		return clockSec
	case "WEEKDAY":
		return p.weekdays[t.Weekday()]
	case "DAY", "DAY_MONTH", "RESULT_DATE":
		switch p.dateOrder {
		case "DE":
			return fmt.Sprintf("%d. %s", day, mon)
		case "CJK":
			return fmt.Sprintf("%d月%d日", t.Month(), day)
		case "KO":
			return fmt.Sprintf("%d월 %d일", t.Month(), day)
		case "ES":
			return fmt.Sprintf("%d %s", day, mon)
		case "FR":
			return fmt.Sprintf("%d %s", day, mon)
		default:
			return fmt.Sprintf("%d %s", day, mon)
		}
	case "DAY_IN_YEAR", "RESULT_YEAR":
		switch p.dateOrder {
		case "DE":
			return fmt.Sprintf("%d. %s %d", day, mon, yr)
		case "CJK":
			return fmt.Sprintf("%d年%d月%d日", yr, t.Month(), day)
		case "KO":
			return fmt.Sprintf("%d년 %d월 %d일", yr, t.Month(), day)
		default:
			return fmt.Sprintf("%d %s %d", day, mon, yr)
		}
	case "SHORT", "SHORT_TIME", "USED", "ELEVATED_UNTIL":
		switch p.dateOrder {
		case "DE":
			return fmt.Sprintf("%d. %s, %s", day, mon, clock)
		case "CJK":
			return fmt.Sprintf("%d月%d日 %s", t.Month(), day, clock)
		case "KO":
			return fmt.Sprintf("%d월 %d일 %s", t.Month(), day, clock)
		default:
			return fmt.Sprintf("%d %s, %s", day, mon, clock)
		}
	case "MOMENT":
		switch p.dateOrder {
		case "DE":
			return t.Format("02.01.2006, 15:04:05")
		case "CJK":
			return fmt.Sprintf("%d年%d月%d日 %s", yr, t.Month(), day, clockSec)
		case "KO":
			return fmt.Sprintf("%d. %d. %d. %s", yr, t.Month(), day, clockSec)
		default:
			return fmt.Sprintf("%d %s %d, %s", day, mon, yr, clockSec)
		}
	case "WHEN", "WRITTEN", "UNTIL", "REFRESHED":
		fallthrough
	default:
		switch p.dateOrder {
		case "DE":
			return t.Format("02.01.2006, 15:04")
		case "CJK":
			return fmt.Sprintf("%d年%d月%d日 %s", yr, t.Month(), day, clock)
		case "KO":
			return fmt.Sprintf("%d. %d. %d. %s", yr, t.Month(), day, clock)
		default:
			return fmt.Sprintf("%d %s %d, %s", day, mon, yr, clock)
		}
	}
}

func formatBytes(lang *surfaces.Language, locale string, bytes float64) string {
	p := profileFor(locale)
	units := []string{"B", "kB", "MB", "GB", "TB"}
	if bytes < 1000 {
		n := formatPlain(p, bytes, 0, 1)
		switch locale {
		case "de":
			return n + " Byte"
		case "ja":
			return n + " バイト"
		case "zh-Hans":
			return n + " 字节"
		case "zh-Hant":
			return n + " 位元組"
		case "ko":
			return n + "바이트"
		case "es":
			if bytes == 1 {
				return n + " byte"
			}
			return n + " bytes"
		case "fr":
			if bytes == 1 {
				return n + " octet"
			}
			return n + " octets"
		default:
			if bytes == 1 {
				return n + " byte"
			}
			return n + " bytes"
		}
	}
	unit := 0
	value := bytes
	for value >= 1000 && unit < len(units)-1 {
		value /= 1000
		unit++
	}
	_ = lang
	switch locale {
	case "fr":
		shortFR := []string{"o", "ko", "Mo", "Go", "To"}
		return formatPlain(p, value, 0, 1) + "\u00a0" + shortFR[unit]
	default:
		return formatPlain(p, value, 0, 1) + " " + units[unit]
	}
}

func formatDuration(lang *surfaces.Language, locale string, ms float64) string {
	p := profileFor(locale)
	if ms < 1000 {
		return fmt.Sprintf(p.durMs, formatNumber(lang, locale, math.Round(ms), ""))
	}
	if ms < 60_000 {
		return fmt.Sprintf(p.durSec, formatNumber(lang, locale, math.Round(ms/100)/10, ""))
	}
	minutes := math.Floor(ms / 60_000)
	secs := math.Round(math.Mod(ms, 60_000) / 1000)
	return fmt.Sprintf(p.durMin, formatNumber(lang, locale, minutes, "")) + p.durJoin +
		fmt.Sprintf(p.durSec, formatNumber(lang, locale, secs, ""))
}

func formatLifetime(lang *surfaces.Language, locale string, seconds float64) string {
	if seconds != 0 && math.Mod(seconds, 3600) == 0 {
		return formatNumber(lang, locale, seconds/3600, "HOURS")
	}
	if seconds != 0 && math.Mod(seconds, 60) == 0 {
		return formatNumber(lang, locale, seconds/60, "MINUTES")
	}
	return formatNumber(lang, locale, seconds, "SECONDS")
}

func shortTokens(lang *surfaces.Language, locale string, count float64) string {
	p := profileFor(locale)
	if p.shortTokensSep != "" && count >= 1000 && count < 999_500 {
		return formatNumber(lang, locale, count/1000, "THOUSANDS") + p.shortTokensSep
	}
	return formatNumber(lang, locale, count, "TOKENS")
}

func shortDollars(lang *surfaces.Language, locale string, amount float64) string {
	p := profileFor(locale)
	if p.shortDollarFmt != "" && amount < 999_950 {
		return fmt.Sprintf(p.shortDollarFmt, formatNumber(lang, locale, amount/1000, "DOLLAR_THOUSANDS"))
	}
	return formatNumber(lang, locale, amount, "KILODOLLARS")
}

func exactDollars(lang *surfaces.Language, locale string, amount float64) string {
	if amount == 0 || amount >= 1 {
		return formatNumber(lang, locale, amount, "CENTS")
	}
	return formatNumber(lang, locale, amount, "FRACTION")
}

func finishSentence(locale, why string) string {
	if why == "" {
		switch locale {
		case "ja", "zh-Hans", "zh-Hant":
			return "。"
		default:
			return "."
		}
	}
	last, _ := utf8.DecodeLastRuneInString(why)
	switch last {
	case '.', '!', '?', '。', '！', '？':
		return why
	}
	switch locale {
	case "ja", "zh-Hans", "zh-Hant":
		return why + "。"
	default:
		return why + "."
	}
}

func isNilArg(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Ptr, reflect.Interface, reflect.Slice, reflect.Map:
		return rv.IsNil()
	default:
		return false
	}
}

func toStr(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func toFloat(v any) float64 {
	if v == nil {
		return 0
	}
	switch x := v.(type) {
	case int:
		return float64(x)
	case int32:
		return float64(x)
	case int64:
		return float64(x)
	case uint:
		return float64(x)
	case uint32:
		return float64(x)
	case uint64:
		return float64(x)
	case float32:
		return float64(x)
	case float64:
		return x
	case bool:
		if x {
			return 1
		}
		return 0
	case string:
		f, _ := strconv.ParseFloat(x, 64)
		return f
	default:
		return 0
	}
}

func toBool(v any) bool {
	if v == nil {
		return false
	}
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return x != ""
	case int:
		return x != 0
	case int64:
		return x != 0
	case float64:
		return x != 0 && !math.IsNaN(x)
	default:
		return !isNilArg(v)
	}
}

func toSlice(v any) []any {
	if v == nil {
		return nil
	}
	if s, ok := v.([]any); ok {
		return s
	}
	if s, ok := v.([]string); ok {
		out := make([]any, len(s))
		for i, it := range s {
			out[i] = it
		}
		return out
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil
	}
	out := make([]any, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		out[i] = rv.Index(i).Interface()
	}
	return out
}

func toStrSlice(v any) []string {
	if v == nil {
		return nil
	}
	if s, ok := v.([]string); ok {
		return s
	}
	raw := toSlice(v)
	out := make([]string, len(raw))
	for i, it := range raw {
		out[i] = toStr(it)
	}
	return out
}

func getProp(v any, key string) any {
	if v == nil {
		return nil
	}
	switch key {
	case "length":
		switch x := v.(type) {
		case string:
			return float64(utf8.RuneCountInString(x))
		case []string:
			return float64(len(x))
		case []any:
			return float64(len(x))
		default:
			rv := reflect.ValueOf(v)
			if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
				return float64(rv.Len())
			}
			return float64(0)
		}
	}
	switch m := v.(type) {
	case map[string]any:
		return m[key]
	case map[string]string:
		return m[key]
	default:
		rv := reflect.ValueOf(v)
		if rv.Kind() == reflect.Ptr {
			if rv.IsNil() {
				return nil
			}
			rv = rv.Elem()
		}
		if rv.Kind() == reflect.Struct {
			f := rv.FieldByName(key)
			if f.IsValid() {
				return f.Interface()
			}
			// Try uppercase first letter (JS camelCase -> Go PascalCase).
			r, size := utf8.DecodeRuneInString(key)
			capKey := string(unicode.ToUpper(r)) + key[size:]
			f = rv.FieldByName(capKey)
			if f.IsValid() {
				return f.Interface()
			}
		}
		return nil
	}
}
