//go:build !js

package gpuprobe

import _ "embed"

//go:embed gpuprobe.gz
var packed []byte
