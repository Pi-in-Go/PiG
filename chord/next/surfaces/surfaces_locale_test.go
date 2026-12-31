package surfaces

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"os/exec"
	"strings"
	"testing"
)

// pi: packages/chord/src/surfaces/translations.ts (canonicalLocale) and language.ts (directionOf), against the Intl of the pinned Node.

const intlBatchSize = 2048

type intlAnswer struct {
	Tag   *string `json:"tag"`
	Canon *string `json:"canon"`
	Dir   *string `json:"dir"`
}

func eachLocaleTag(yield func(string)) {
	for _, tag := range []string{
		"pt-br", "iw", "ac", "aa-AB", "en-XX", "eng", "alb", "zh-hant-tw", "en-u-ca-gregory", "de-DE-u-co-phonebk", "i-klingon", "en-US-POSIX",
		"und", "EN", "es-419", "sr-Latn-RS", "in", "mo", "art-lojban", "cmn", "zh-cmn-Hans", "en-GB-oed", "ji", "sh", "no", "tl", "zh-min-nan",
		"de-1996", "en-x-foo", "x-private", "", "en_US", "fil", "qaa", "en-Latn-US", "ar-SA-u-nu-latn", "ja-JP-u-ca-japanese",
		"ar", "he", "fa", "ur", "ps", "sd", "ckb", "yi", "dv", "ug", "az-Arab", "az-IR", "pa-PK", "ks", "syr", "ku-Arab", "mzn", "uz-Arab",
		"ms-Arab", "ha-Arab", "rhg", "nqo", "ff-Adlm", "sd-Deva", "pa-Arab", "ku", "lrc", "glk", "bal", "arc", "sam", "ar-EG", "ru-SU", "uz-SU",
		"en-US-u-kn-true", "en-u-kn-true-ca-gregory", "en-t-fr-ca", "en-t-m0-name", "en-a-bbb-u-ca-x", "en-a", "en-u", "en-x", "en-x-", "en-",
		"-en", "en--US", "EN-latn-us", "de-de-1996", "de-1996-1996", "abcd", "abcde", "abcdefgh", "abcdefghi", "en-u-ca", "en-U-CA-GREGORY",
		"en-u-attr-ca-gregory", "en-u-ca-gregory-ca-buddhist", "sr-Cyrl-CS", "hy-arevela", "ja-Latn-hepburn-heploc", "zh-guoyu", "cel-gaulish",
		"en-US-u-va-posix", "en-polytoni", "el-polytoni", "ru-SU-u-co-x", "en-ABCDE", "en-1234", "en-123", "en-12", "en-a1b2c", "und-Latn",
		"und-US", "x-i-foo", "i-ami", "sgn-BE-FR", "en-GB-x-twain", "en-US-x-a", "en-x-a-b", "en-x-a-bcdefghij", "en-t-en-latn-us-t0-abc",
	} {
		yield(tag)
	}
	for _, a := range "abcdefghijklmnopqrstuvwxyz" {
		for _, b := range "abcdefghijklmnopqrstuvwxyz" {
			yield(string(a) + string(b))
			for _, c := range "abcdefghijklmnopqrstuvwxyz" {
				yield(string(a) + string(b) + string(c))
			}
		}
	}
	for _, language := range []string{"en", "ru", "uz", "sr", "zh", "de", "fr", "sh"} {
		for _, a := range "ABCDEFGHIJKLMNOPQRSTUVWXYZ" {
			for _, b := range "ABCDEFGHIJKLMNOPQRSTUVWXYZ" {
				yield(language + "-" + string(a) + string(b))
			}
		}
		for i := range 1000 {
			yield(fmt.Sprintf("%s-%03d", language, i))
		}
	}
	eachAliasTag(yield)
	// Random well-formed and malformed tags, seeded.
	random := rand.New(rand.NewSource(7))
	// Languages first, then subtags.
	languages := []string{"en", "de", "zh", "sr", "ar", "ja", "fr", "abc", "ab", "und", "nu", "uz", "ru", "tw", "TW", "bh", "Bh", "tnf"}
	pieces := []string{"en", "de", "Latn", "Hant", "Arab", "US", "DE", "GB", "419", "1996", "rozaj", "posix", "u", "t", "x", "a", "ca", "co", "nu",
		"gregory", "phonebk", "latn", "fr", "abc", "ab", "k0", "m0", "und", "hepburn", "heploc", "aaland", "polytoni", "xyzzy12345",
		"true", "yes", "names", "islamicc", "hongkong", "tz", "x"}
	var parts [6]string
	for range 3000 {
		n := 1 + random.Intn(6)
		parts[0] = languages[random.Intn(len(languages))]
		for i := 1; i < n; i++ {
			parts[i] = pieces[random.Intn(len(pieces))]
		}
		yield(strings.Join(parts[:n], "-"))
	}
}

// eachAliasTag yields the tags of the alias rules Intl.getCanonicalLocales has beyond a bare language, a region and a variant (listed from the
// data the generator probes Node for): the value aliases of `-u-` keywords and `-t-` fields, every three-letter value of the keywords that have
// aliases, the aliases that need more than the language and the region (`tw-AA`, `sgn-BR`, `Qaai`), and every language with a few regions.
func eachAliasTag(yield func(string)) {
	emit := func(tags ...string) {
		for _, tag := range tags {
			yield(tag)
		}
	}
	emit(
		"en-u-ca-islamicc", "en-u-ca-ethiopic-amete-alem", "en-u-ca-gregory", "en-u-ca-islamic-civil", "en-u-ks-primary", "en-u-ks-tertiary", "en-u-ks-level2",
		"en-u-ms-imperial", "en-u-ms-uksystem", "en-u-tz-cnckg", "en-u-tz-eire", "en-u-tz-utc", "en-u-tz-cet", "en-u-tz-uct", "en-u-sd-no23", "en-u-rg-no23",
		"en-u-sd-fra", "en-u-sd-frl", "en-u-rg-frg", "en-u-kb-yes", "en-u-kn-yes", "en-u-kb-no", "en-u-kb-true", "en-u-kb-false", "en-u-kf-yes", "en-u-ca-yes",
		"en-u-nu-traditio", "en-u-co-big5han", "en-u-co-phonebk", "en-u-hc-h12", "en-u-ca-islamicc-nu-latn", "und-u-ca-islamicc", "de-DE-u-co-phonebk-ca-islamicc",
		"en-u-true", "en-u-yes", "en-u-true-yes", "en-u-attr-ca-islamicc", "en-u-ca-islamicc-ca-gregory", "en-u-ca-ethiopic-amete-alem-nu-latn", "en-u-ca-ethiopic-amete", "en-u-ca-ethiopic", "iw-u-ca-islamicc",
		"he-t-he-u-ca-islamicc", "en-t-m0-names", "en-t-m0-prprname", "en-t-m0-ungegn", "en-t-m0-bgn", "en-t-fr-m0-names-d0-lower", "en-t-fr-latn-m0-names",
		"und-Qaai", "en-qaai", "en-Qaai-US", "sh-Qaai", "iw-qaai-IL", "und-Zinh",
		"tw", "tw-AA", "tw-US", "tw-Latn", "tw-u-ca-gregory", "tw-x-a", "tw-1996", "tw-US-u-nu-latn", "tnf-AF", "swc-CD", "prs-AF", "drw-AF", "cnr-ME", "cnr-Latn", "bh-IN",
		"sgn-BR", "sgn-br", "sgn-BR-u-ca-gregory", "sgn-Latn-BR", "sgn-US", "sgn-840", "sgn-BE-FR", "sgn-BE-NL", "sgn-CH-DE", "sgn-DD", "sgn-FX", "sgn-BR-x-a", "sgn-BR-1996",
	)
	// Every alias the tables have (the generator found them in Node), alone and among other subtags and extensions.
	for pair := range unicodeValueAliases {
		emit("en-u-"+pair, "de-DE-u-co-phonebk-"+pair, "und-u-attr-"+pair+"-nu-latn", "fr-u-"+pair+"-x-priv")
	}
	for pair := range transformedValueAliases {
		emit("en-t-"+pair, "en-t-fr-"+pair, "de-t-en-latn-"+pair+"-d0-lower", "en-t-"+pair+"-u-ca-gregory")
	}
	for language := range qualifiedLanguageAliases {
		emit(language, language+"-AA", language+"-Latn", language+"-1996", language+"-x-a", language+"-u-ca-gregory", language+"-Latn-US-u-nu-latn")
	}
	for pair := range languageRegionRules {
		emit(pair, pair+"-u-ca-gregory", pair+"-x-a", pair+"-1996", strings.Replace(pair, "-", "-Latn-", 1))
	}
	for script := range scriptAliases {
		emit("und-"+script, "en-"+script+"-US", "sh-"+script, "en-"+strings.ToLower(script)+"-1996")
	}
	// The review's classes: time zone aliases of six letters and more, the qualified languages in capitals and as a `-t-` source, a lone `true`
	// in a private use.
	for _, word := range []string{"factory", "hongkong", "iceland", "israel", "jamaica", "mxstis", "navajo", "poland", "portugal", "turkey", "usnavajo", "japan", "singapore", "egypt", "cuba", "eire", "gb", "gmt", "libya", "nz", "prc", "roc", "rok", "uct", "utc", "zulu"} {
		emit("en-u-tz-"+word, "de-u-ca-gregory-tz-"+word, "en-u-tz-"+word+"-nu-latn")
	}
	for _, language := range []string{"tw", "tnf", "swc", "prs", "drw", "cnr", "bh"} {
		cases := []string{language, strings.ToUpper(language), strings.ToUpper(language[:1]) + language[1:], language[:1] + strings.ToUpper(language[1:])}
		for _, each := range cases {
			emit(each, each+"-AA", each+"-Latn", each+"-Latn-US", each+"-1996", each+"-u-ca-gregory", each+"-x-a", "en-t-"+each, "en-t-"+each+"-latn", "en-t-"+each+"-AA", "en-t-"+each+"-m0-names")
		}
	}
	emit("en-x-true", "en-X-TRUE", "en-u-ca-gregory-x-true", "en-t-ja-x-true", "en-x-true-a", "en-x-a-true", "x-true", "en-t-ja-x-true-a", "en-u-x-true", "en-a-bbb-x-true")
	keys := []string{"ca", "co", "ks", "ms", "nu", "tz", "rg", "sd", "kb", "kn", "kc", "kf", "kh", "kk", "kr", "kv", "hc", "fw", "lb", "lw", "mu", "ss", "va", "cu", "em", "dx"}
	for _, key := range keys {
		for _, a := range "abcdefghijklmnopqrstuvwxyz" {
			for _, b := range "abcdefghijklmnopqrstuvwxyz" {
				for _, c := range "abcdefghijklmnopqrstuvwxyz" {
					yield("en-u-" + key + "-" + string(a) + string(b) + string(c))
				}
			}
		}
	}
	// Every language with a region that is deprecated, one that is not, a script and a variant.
	for _, a := range "abcdefghijklmnopqrstuvwxyz" {
		for _, b := range "abcdefghijklmnopqrstuvwxyz" {
			for _, c := range "abcdefghijklmnopqrstuvwxyz" {
				language := string(a) + string(b) + string(c)
				emit(language+"-AA", language+"-BR", language+"-SU", language+"-Latn", language+"-u-ca-gregory")
				if language[2] == 'a' {
					emit(language[:2]+"-AA", language[:2]+"-BR", language[:2]+"-SU", language[:2]+"-Latn", language[:2]+"-u-ca-gregory")
				}
			}
		}
	}
}

func TestLocaleTablesMatchIntl(t *testing.T) {
	// One request in flight: neither process retains the corpus or its answers between batches.
	cmd := exec.CommandContext(t.Context(), "node", "testdata/locale_oracle.mjs")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
		if t.Failed() && stderr.Len() != 0 {
			t.Log(stderr.String())
		}
	}()
	enc, dec := json.NewEncoder(stdin), json.NewDecoder(stdout)
	dec.DisallowUnknownFields()
	batchID := 0
	failures := 0
	bad := func(format string, args ...any) {
		t.Helper()
		t.Errorf(format, args...)
		if failures++; failures >= 60 {
			t.Fatal("too many differences")
		}
	}
	batch := make([]string, 0, intlBatchSize)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		batchID++
		if err := enc.Encode(struct {
			ID   int      `json:"id"`
			Tags []string `json:"tags"`
		}{batchID, batch}); err != nil {
			t.Fatalf("write Intl batch %d: %v", batchID, err)
		}
		var reply struct {
			ID      int          `json:"id"`
			Answers []intlAnswer `json:"answers"`
		}
		if err := dec.Decode(&reply); err != nil {
			t.Fatalf("read Intl batch %d: %v", batchID, err)
		}
		if reply.ID != batchID || len(reply.Answers) != len(batch) {
			t.Fatalf("Intl returned batch %d with %d answers; want batch %d with %d", reply.ID, len(reply.Answers), batchID, len(batch))
		}
		for i, tag := range batch {
			want := reply.Answers[i]
			if want.Tag == nil || *want.Tag != tag {
				t.Fatalf("Intl batch %d item %d did not answer %q", batchID, i, tag)
			}
			canon, ok := CanonicalLocale(tag)
			switch {
			case want.Canon == nil && ok:
				bad("CanonicalLocale(%q) = %q, Intl refuses it", tag, canon)
			case want.Canon != nil && !ok:
				bad("CanonicalLocale(%q) refuses it, Intl says %q", tag, *want.Canon)
			case want.Canon != nil && canon != *want.Canon:
				bad("CanonicalLocale(%q) = %q, Intl says %q", tag, canon, *want.Canon)
			}
			if want.Dir != nil {
				dir, err := directionOf(tag)
				if err != nil || dir != *want.Dir {
					bad("directionOf(%q) = %q (%v), Intl says %q", tag, dir, err, *want.Dir)
				}
			}
		}
		clear(batch)
		batch = batch[:0]
	}
	eachLocaleTag(func(tag string) {
		batch = append(batch, tag)
		if len(batch) == intlBatchSize {
			flush()
		}
	})
	flush()
	if err := stdin.Close(); err != nil {
		t.Fatal(err)
	}
	if token, err := dec.Token(); err != io.EOF {
		t.Fatalf("unexpected trailing Intl output: %v, %v", token, err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("Intl oracle: %v", err)
	}
}
