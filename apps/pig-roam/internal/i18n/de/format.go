// Package de ports upstream apps/p4/plugins/translations-de:
// all 29 German translation catalogs (1,565 message entries), the Catalogs
// registry, the Translations-contributing web facet, and lookup/fallback/
// interpolation helpers.
package de

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

var germanShortMonths = [12]string{
	"Jan.", "Feb.", "März", "Apr.", "Mai", "Juni",
	"Juli", "Aug.", "Sept.", "Okt.", "Nov.", "Dez.",
}

var germanWeekdays = [7]string{
	"Sonntag", "Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag",
}

func argStr(args []any, idx int) string {
	if idx < 0 || idx >= len(args) || args[idx] == nil {
		return ""
	}
	return fmt.Sprint(args[idx])
}

func argFloat(args []any, idx int) float64 {
	if idx < 0 || idx >= len(args) || args[idx] == nil {
		return 0
	}
	switch v := args[idx].(type) {
	case int:
		return float64(v)
	case int64:
		return float64(v)
	case int32:
		return float64(v)
	case uint:
		return float64(v)
	case uint64:
		return float64(v)
	case float64:
		return v
	case float32:
		return float64(v)
	case string:
		f, _ := strconv.ParseFloat(v, 64)
		return f
	default:
		return 0
	}
}

func argInt(args []any, idx int) int {
	return int(math.Trunc(argFloat(args, idx)))
}

func argNumStr(args []any, idx int) string {
	if idx < 0 || idx >= len(args) || args[idx] == nil {
		return "0"
	}
	switch v := args[idx].(type) {
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		if v == math.Trunc(v) {
			return strconv.FormatInt(int64(v), 10)
		}
		return strings.ReplaceAll(strconv.FormatFloat(v, 'f', -1, 64), ".", ",")
	default:
		return fmt.Sprint(v)
	}
}

func ternaryCount(cond bool, a, b func() string) string {
	if cond {
		return a()
	}
	return b()
}

func localTimeFromMs(ms float64) time.Time {
	sec := int64(ms) / 1000
	nsec := (int64(ms) % 1000) * int64(time.Millisecond)
	return time.Unix(sec, nsec).In(time.Local)
}

func formatTimeOpt(_ *surfaces.Language, atMs float64, opt string) string {
	t := localTimeFromMs(atMs)
	switch opt {
	case "WHEN", "WRITTEN", "UNTIL":
		// German {dateStyle: "medium", timeStyle: "short"} -> "03.11.2026, 14:05"
		return t.Format("02.01.2006, 15:04")
	case "SHORT":
		// German {month: "short", day: "numeric", hour: "numeric", minute: "2-digit"}
		return fmt.Sprintf("%d. %s, %s", t.Day(), germanShortMonths[t.Month()-1], t.Format("15:04"))
	case "DAY_MONTH", "DAY":
		// German {day: "numeric", month: "short"} -> "3. Nov."
		return fmt.Sprintf("%d. %s", t.Day(), germanShortMonths[t.Month()-1])
	case "DAY_IN_YEAR":
		// German {day: "numeric", month: "short", year: "numeric"} -> "3. Nov. 2026"
		return fmt.Sprintf("%d. %s %d", t.Day(), germanShortMonths[t.Month()-1], t.Year())
	case "CLOCK":
		// German {hour: "2-digit", minute: "2-digit", hourCycle: "h23"} -> "14:05"
		return t.Format("15:04")
	case "WEEKDAY":
		// German {weekday: "long"} -> "Dienstag"
		return germanWeekdays[t.Weekday()]
	default:
		return t.Format("02.01.2006, 15:04")
	}
}

func formatNumberOpt(lang *surfaces.Language, val float64, opt string) string {
	switch opt {
	case "":
		if lang != nil {
			if s, err := surfaces.FormatNumber(lang, val, nil); err == nil {
				return s
			}
		}
		return formatGermanPlain(val, 0, 3)
	case "TOKENS":
		return formatGermanCompact(val)
	case "PERCENT":
		return formatGermanPlain(val*100, 0, 0) + " %"
	case "DOLLARS":
		return formatGermanPlain(val, 0, 0) + " $"
	case "KILODOLLARS":
		return formatGermanCompact(val) + " $"
	case "CENTS":
		return formatGermanPlain(val, 2, 2) + " $"
	case "FRACTION":
		return formatGermanSig(val, 2) + " $"
	default:
		return formatGermanPlain(val, 0, 3)
	}
}

func formatGermanPlain(val float64, minFrac, maxFrac int) string {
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
	grouped := groupGermanInt(intPart)
	var out strings.Builder
	if neg && (grouped != "0" || fracPart != "") {
		out.WriteByte('-')
	}
	out.WriteString(grouped)
	if fracPart != "" {
		out.WriteByte(',')
		out.WriteString(fracPart)
	}
	return out.String()
}

func groupGermanInt(digits string) string {
	n := len(digits)
	if n <= 3 {
		return digits
	}
	var out strings.Builder
	rem := n % 3
	if rem > 0 {
		out.WriteString(digits[:rem])
		if rem < n {
			out.WriteByte('.')
		}
	}
	for i := rem; i < n; i += 3 {
		out.WriteString(digits[i : i+3])
		if i+3 < n {
			out.WriteByte('.')
		}
	}
	return out.String()
}

func formatGermanCompact(val float64) string {
	abs := math.Abs(val)
	switch {
	case abs >= 1_000_000_000:
		return formatGermanPlain(val/1_000_000_000, 0, 1) + " Mrd."
	case abs >= 1_000_000:
		return formatGermanPlain(val/1_000_000, 0, 1) + " Mio."
	case abs >= 1_000:
		return formatGermanPlain(val/1_000, 0, 1) + " Tsd."
	default:
		return formatGermanPlain(val, 0, 1)
	}
}

func formatGermanSig(val float64, sigDigits int) string {
	if val == 0 {
		return "0,00"
	}
	s := strconv.FormatFloat(val, 'g', sigDigits, 64)
	if !strings.ContainsAny(s, "eE") {
		return strings.ReplaceAll(s, ".", ",")
	}
	return formatGermanPlain(val, 2, 4)
}

func exactDollarsDE(amount float64) string {
	if amount == 0 || amount >= 1 {
		return formatNumberOpt(nil, amount, "CENTS")
	}
	return formatNumberOpt(nil, amount, "FRACTION")
}

func sentenceDE(why string) string {
	if why == "" {
		return "."
	}
	last := why[len(why)-1]
	if last == '.' || last == '!' || last == '?' {
		return why
	}
	return why + "."
}

func customMsg_catalogTranscript_stepTime(_ *surfaces.Language, args ...any) (string, error) {
	if len(args) < 1 {
		return "", fmt.Errorf("pi.transcript.stepTime: expected 1 args, got %d", len(args))
	}
	ms := argFloat(args, 0)
	switch {
	case ms < 1000:
		return fmt.Sprintf("%d ms", int(math.Round(ms))), nil
	case ms < 10_000:
		tenths := math.Floor(ms/100) / 10
		return strings.ReplaceAll(fmt.Sprintf("%.1f", tenths), ".", ",") + " s", nil
	case ms < 60_000:
		return fmt.Sprintf("%d s", int(math.Floor(ms/1000))), nil
	default:
		mins := int(math.Floor(ms / 60_000))
		secs := int(math.Floor(ms/1000)) % 60
		return fmt.Sprintf("%d min %02d s", mins, secs), nil
	}
}

func customMsg_catalogTranscript_elapsed(_ *surfaces.Language, args ...any) (string, error) {
	if len(args) < 1 {
		return "", fmt.Errorf("pi.transcript.elapsed: expected 1 args, got %d", len(args))
	}
	seconds := argInt(args, 0)
	if seconds < 60 {
		return fmt.Sprintf("%d s", seconds), nil
	}
	return fmt.Sprintf("%d min %02d s", seconds/60, seconds%60), nil
}

func customMsg_catalogTranscript_joined(_ *surfaces.Language, args ...any) (string, error) {
	if len(args) < 1 {
		return "", fmt.Errorf("pi.transcript.joined: expected 1 args, got %d", len(args))
	}
	parts := extractStringSlice(args[0])
	out := make([]string, len(parts))
	for i, part := range parts {
		if i > 0 && strings.HasPrefix(part, "Ein") {
			runes := []rune(part)
			runes[0] = unicode.ToLower(runes[0])
			out[i] = string(runes)
		} else {
			out[i] = part
		}
	}
	return strings.Join(out, ", "), nil
}

type uploadFailureItem struct {
	Name string
	Why  string
}

func customMsg_catalogTranscript_didntUpload(_ *surfaces.Language, args ...any) (string, error) {
	if len(args) < 1 {
		return "", fmt.Errorf("pi.transcript.didntUpload: expected 1 args, got %d", len(args))
	}
	items := extractFailedUploads(args[0])
	if len(items) == 1 {
		return fmt.Sprintf("%s wurde nicht hochgeladen: %s", items[0].Name, sentenceDE(items[0].Why)), nil
	}
	formatted := make([]string, len(items))
	for i, it := range items {
		formatted[i] = fmt.Sprintf("%s (%s)", it.Name, it.Why)
	}
	return fmt.Sprintf("%d Dateien wurden nicht hochgeladen: %s.", len(items), strings.Join(formatted, ", ")), nil
}

func customMsg_catalogTranscript_leftOut(_ *surfaces.Language, args ...any) (string, error) {
	if len(args) < 2 {
		return "", fmt.Errorf("pi.transcript.leftOut: expected 2 args, got %d", len(args))
	}
	names := extractStringSlice(args[0])
	limit := argStr(args, 1)
	prefix := fmt.Sprintf("%d Dateien wurden", len(names))
	if len(names) == 1 {
		prefix = "1 Datei wurde"
	}
	clauses := make([]string, len(names))
	for i, name := range names {
		clauses[i] = fmt.Sprintf("%s ist größer als %s", name, limit)
	}
	return fmt.Sprintf("%s nicht angehängt: %s.", prefix, strings.Join(clauses, ", und ")), nil
}

func customMsg_catalogTranscript_contextSize(lang *surfaces.Language, args ...any) (string, error) {
	if len(args) < 1 {
		return "", fmt.Errorf("pi.transcript.contextSize: expected 1 args, got %d", len(args))
	}
	if isNilArg(args[0]) {
		return "/–", nil
	}
	return "/" + formatNumberOpt(lang, argFloat(args, 0), "TOKENS"), nil
}

func customMsg_catalogTranscript_contextFigureName(lang *surfaces.Language, args ...any) (string, error) {
	if len(args) < 2 {
		return "", fmt.Errorf("pi.transcript.contextFigureName: expected 2 args, got %d", len(args))
	}
	used := formatNumberOpt(lang, argFloat(args, 0), "")
	if isNilArg(args[1]) {
		return fmt.Sprintf("Kontext: %s Tokens", used), nil
	}
	size := formatNumberOpt(lang, argFloat(args, 1), "")
	return fmt.Sprintf("Kontext: %s von %s Tokens belegt", used, size), nil
}

func customMsg_catalogTranscript_cacheFigure(lang *surfaces.Language, args ...any) (string, error) {
	if len(args) < 1 {
		return "", fmt.Errorf("pi.transcript.cacheFigure: expected 1 args, got %d", len(args))
	}
	if isNilArg(args[0]) {
		return "CH –", nil
	}
	return "CH " + formatNumberOpt(lang, argFloat(args, 0), "PERCENT"), nil
}

func customMsg_catalogTranscript_cacheFigureName(lang *surfaces.Language, args ...any) (string, error) {
	if len(args) < 1 {
		return "", fmt.Errorf("pi.transcript.cacheFigureName: expected 1 args, got %d", len(args))
	}
	if isNilArg(args[0]) {
		return "Cache-Trefferquote: noch keine Anfrage", nil
	}
	return "Cache-Trefferquote: " + formatNumberOpt(lang, argFloat(args, 0), "PERCENT"), nil
}

func customMsg_catalogTranscript_costFigure(lang *surfaces.Language, args ...any) (string, error) {
	if len(args) < 1 {
		return "", fmt.Errorf("pi.transcript.costFigure: expected 1 args, got %d", len(args))
	}
	amount := argFloat(args, 0)
	if amount > 0 && amount < 1 {
		return "<" + formatNumberOpt(lang, 1, "DOLLARS"), nil
	}
	if amount < 1000 {
		return formatNumberOpt(lang, amount, "DOLLARS"), nil
	}
	return formatNumberOpt(lang, amount, "KILODOLLARS"), nil
}

func customMsg_catalogTranscript_costFigureName(_ *surfaces.Language, args ...any) (string, error) {
	if len(args) < 1 {
		return "", fmt.Errorf("pi.transcript.costFigureName: expected 1 args, got %d", len(args))
	}
	return "Kosten dieser Unterhaltung: " + exactDollarsDE(argFloat(args, 0)), nil
}

func customMsg_catalogTranscript_money(_ *surfaces.Language, args ...any) (string, error) {
	if len(args) < 1 {
		return "", fmt.Errorf("pi.transcript.money: expected 1 args, got %d", len(args))
	}
	return exactDollarsDE(argFloat(args, 0)), nil
}

func isNilArg(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	return rv.Kind() == reflect.Ptr && rv.IsNil()
}

func extractStringSlice(v any) []string {
	switch s := v.(type) {
	case []string:
		return s
	case []any:
		out := make([]string, len(s))
		for i, item := range s {
			out[i] = fmt.Sprint(item)
		}
		return out
	default:
		return nil
	}
}

func extractFailedUploads(v any) []uploadFailureItem {
	rv := reflect.ValueOf(v)
	if !rv.IsValid() || (rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array) {
		return nil
	}
	out := make([]uploadFailureItem, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		elem := rv.Index(i).Interface()
		switch m := elem.(type) {
		case map[string]any:
			out[i] = uploadFailureItem{Name: fmt.Sprint(m["name"]), Why: fmt.Sprint(m["why"])}
		case map[string]string:
			out[i] = uploadFailureItem{Name: m["name"], Why: m["why"]}
		default:
			er := reflect.ValueOf(elem)
			if er.Kind() == reflect.Struct {
				if nf := er.FieldByName("Name"); nf.IsValid() {
					out[i].Name = fmt.Sprint(nf.Interface())
				}
				if wf := er.FieldByName("Why"); wf.IsValid() {
					out[i].Why = fmt.Sprint(wf.Interface())
				}
			}
		}
	}
	return out
}
