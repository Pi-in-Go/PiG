// SPDX-License-Identifier: MIT
package extension_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
)

func TestProviderModelConfigRankLabelAndClassifierCompat(t *testing.T) {
	cost := `"cost":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0}`
	cases := map[string]string{
		"chat with rank and label":                `{"id":"acme-chat-eu","name":"Acme Chat","reasoning":false,"input":["text"],` + cost + `,"contextWindow":128000,"maxTokens":4096,"rank":1,"label":"EU region"}`,
		"classifier with compat, rank, and label": `{"id":"cls-1","name":"Classifier","type":"classifier","api":"typesafe-system-one","input":["text","image"],` + cost + `,"contextWindow":8192,"rank":2,"label":"hf cache · same repo as qwen","compat":{"imageInput":"images","sendImageOptInHeader":false}}`,
	}
	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			var cfg extension.ProviderModelConfig
			if err := json.Unmarshal([]byte(input), &cfg); err != nil {
				t.Fatal(err)
			}
			if cfg.Rank == 0 || cfg.Label == "" {
				t.Fatalf("decoded rank=%v label=%q, want non-zero", cfg.Rank, cfg.Label)
			}
			out, err := json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			var got, want map[string]any
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(input), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("round trip\n got  %s\n want %s", out, input)
			}
		})
	}
}
