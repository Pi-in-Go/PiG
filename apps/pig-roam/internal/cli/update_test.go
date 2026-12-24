// SPDX-License-Identifier: MIT

package cli

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestUpdateSaysWhatThereIsAndRefusesWhatItCannotReplace(t *testing.T) {
	list := `[{"tag_name":"apps/pig-roam/v0.3.0"}]`
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(list)) }))
	defer web.Close()
	t.Setenv("PIG_ROAM_RELEASES_URL", web.URL)
	for _, c := range []struct {
		current string
		check   bool
		want    int
	}{{"0.2.0", true, 0}, {"0.3.0", false, 0}, {"0.2.0", false, 1}} {
		if got := runUpdate(t.Context(), c.current, "dev", c.check); got != c.want {
			t.Errorf("from %s (check %t): exit %d, want %d", c.current, c.check, got, c.want)
		}
	}
	list = `[]`
	if got := runUpdate(t.Context(), "0.2.0", "dev", true); got != 1 {
		t.Errorf("without a release: exit %d", got)
	}
	if got := RunUpdate([]string{"now"}); got != 2 {
		t.Errorf("an unknown word: exit %d", got)
	}
}
