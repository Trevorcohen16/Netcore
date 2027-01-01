package httpapi

import "testing"

func TestParseHistoryWindow(t *testing.T) {
	tests := []struct {
		name   string
		input  string
		want   historyWindow
		valid  bool
	}{
		{name: "default", input: "", want: historyWindow{interval: "24 hours", bucket: "5 minutes"}, valid: true},
		{name: "one hour", input: "1h", want: historyWindow{interval: "1 hour", bucket: "1 minute"}, valid: true},
		{name: "seven days", input: "7d", want: historyWindow{interval: "7 days", bucket: "1 hour"}, valid: true},
		{name: "thirty days", input: "30d", want: historyWindow{interval: "30 days", bucket: "6 hours"}, valid: true},
		{name: "reject arbitrary interval", input: "1 year", valid: false},
		{name: "reject SQL-like input", input: "24 hours; DROP TABLE devices", valid: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, valid := parseHistoryWindow(tt.input)
			if valid != tt.valid {
				t.Fatalf("valid = %v, want %v", valid, tt.valid)
			}
			if valid && got != tt.want {
				t.Fatalf("window = %+v, want %+v", got, tt.want)
			}
		})
	}
}
