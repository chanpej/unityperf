package gpuprobe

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
	// Both libraries are MIT licensed: their notices have to travel along.
	for _, text := range []string{"Arm Limited", "Imagination Technologies", "Permission is hereby granted"} {
		if !bytes.Contains(data, []byte(text)) {
			t.Fatal("missing notice: ", text)
		}
	}
	// A test build with invented numbers must never ship.
	if !bytes.Contains(data, []byte("/dev/mali0")) || !bytes.Contains(data, []byte("libPVRScopeServices.so")) {
		t.Fatal("built without the real counter sources")
	}
}
