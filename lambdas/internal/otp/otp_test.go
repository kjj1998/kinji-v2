package otp

import "testing"

func TestLooks(t *testing.T) {
	for text, want := range map[string]bool{
		"Your OTP is 123456. Do not share.":              true,
		"your otp is 1234":                               true,
		"One-time password 87654321":                     true,
		"security code: 4821":                            true,
		"Your OTP is 123 456":                            true,
		"Your OTP is 123-456":                            true,
		"123456 is your Grab activation code":            true,
		"your code is 4821":                              true,
		"how much did i spend on food in 2026":           false, // a number, no keyword
		"how do i share my otp":                          false, // a keyword, no number
		"contact 12345678":                               false, // "tac" inside a word
		"A transaction of SGD 93.46 with your card 1234": false,
		"": false,
	} {
		if got := Looks([]byte(text)); got != want {
			t.Errorf("Looks(%q) = %v, want %v", text, got, want)
		}
	}
}
