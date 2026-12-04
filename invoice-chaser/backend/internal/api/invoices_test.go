package api

import "testing"

func TestParseAmountCents(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    int64
		wantErr bool
	}{
		{name: "whole amount", input: "125", want: 12500},
		{name: "two decimal places", input: "125.50", want: 12550},
		{name: "one decimal place", input: "1.2", want: 120},
		{name: "leading zero fractional amount", input: "0.01", want: 1},
		{name: "excess fractional precision", input: "1.005", wantErr: true},
		{name: "exponent notation", input: "1e2", wantErr: true},
		{name: "missing whole digits", input: ".50", wantErr: true},
		{name: "missing fractional digits", input: "1.", wantErr: true},
		{name: "negative amount", input: "-1.00", wantErr: true},
		{name: "amount overflow", input: "92233720368547759", wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseAmountCents(test.input)
			if (err != nil) != test.wantErr {
				t.Fatalf("parseAmountCents(%q) error = %v, wantErr %t", test.input, err, test.wantErr)
			}
			if err == nil && got != test.want {
				t.Fatalf("parseAmountCents(%q) = %d, want %d", test.input, got, test.want)
			}
		})
	}
}
