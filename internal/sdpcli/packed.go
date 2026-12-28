//go:build !js

package sdpcli

import _ "embed"

//go:embed sdpcli.gz
var packed []byte
