package idcard

import _ "embed"

// logo.svg is a stand-in for the Infinit-O Foundation mark drawn to match
// the feeding-program ID mockup. The repo has no official IOGF logo file
// (static/img/infinity.svg is a generic infinity symbol). Replace this
// file with the foundation's vector artwork when it is available.
//
//go:embed logo.svg
var logoSVG string

// LogoSVG is the inline foundation mark printed at the top of each card.
func LogoSVG() string {
	return logoSVG
}
