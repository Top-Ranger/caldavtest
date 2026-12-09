package assets

import _ "embed"

//go:embed logo.svg
var logoSVG []byte

func Logo() []byte {
	return logoSVG
}
