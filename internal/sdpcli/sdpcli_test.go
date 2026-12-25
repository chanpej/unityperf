package sdpcli

import (
	"bytes"
	"debug/elf"
	"testing"
)

func TestProgram(t *testing.T) {
	data, err := Program()
	if err != nil {
		t.Fatal(err)
	}
	file, err := elf.NewFile(bytes.NewReader(data))
	if err != nil || file.Machine != elf.EM_AARCH64 {
		t.Fatal("not an arm64 program", err)
	}
}
