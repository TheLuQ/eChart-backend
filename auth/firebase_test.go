package auth

import (
	"reflect"
	"testing"
)

func TestBandsFromClaims(t *testing.T) {
	tests := []struct {
		name    string
		claims  map[string]interface{}
		want    []Band
		wantErr bool
	}{
		{
			name:   "missing claim returns an empty array",
			claims: map[string]interface{}{},
			want:   []Band{},
		},
		{
			name: "parses band objects",
			claims: map[string]interface{}{
				"bands": []interface{}{
					map[string]interface{}{"id": "another-band", "name": "Another Band"},
				},
			},
			want: []Band{{ID: "another-band", Name: "Another Band"}},
		},
		{
			name: "rejects a claim that is not an array",
			claims: map[string]interface{}{
				"bands": map[string]interface{}{"id": "another-band", "name": "Another Band"},
			},
			wantErr: true,
		},
		{
			name: "rejects a band without required fields",
			claims: map[string]interface{}{
				"bands": []interface{}{map[string]interface{}{"id": "another-band"}},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := bandsFromClaims(tt.claims)
			if (err != nil) != tt.wantErr {
				t.Fatalf("bandsFromClaims() error = %v, wantErr %t", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("bandsFromClaims() = %v, want %v", got, tt.want)
			}
		})
	}
}
