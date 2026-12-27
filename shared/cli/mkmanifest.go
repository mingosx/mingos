//go:build ignore

// Writes manifest_windows_amd64.syso (what it is for: sys_windows.go), the same
// bytes every time:
//
//	go run shared/cli/mkmanifest.go shared/cli/manifest_windows_amd64.syso
//
// It is an object file of one section, .rsrc, which holds one resource, the
// manifest below: three directories, by type, name and language, then where the
// text lies, then the text.
package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"log"
	"os"
)

const manifest = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3"><security><requestedPrivileges>
    <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
  </requestedPrivileges></security></trustInfo>
</assembly>
`

// directory is a resource directory of one entry.
type directory struct {
	_          [14]byte
	Entries    uint16
	ID, Offset uint32
}

func main() {
	const (
		typeManifest = 24
		isDirectory  = 1 << 31 // in Offset: another directory lies there, not a resource
		header       = 20 + 40 // the file's and the section's
		text         = 3*24 + 16
	)
	padded := append([]byte(manifest), make([]byte, -len(manifest)&3)...)
	size := uint32(text + len(padded))
	name := [8]uint8([]byte(".rsrc\x00\x00\x00"))
	var out bytes.Buffer
	for _, part := range []any{
		pe.FileHeader{Machine: pe.IMAGE_FILE_MACHINE_AMD64, NumberOfSections: 1, PointerToSymbolTable: header + size + 10, NumberOfSymbols: 1},
		pe.SectionHeader32{Name: name, SizeOfRawData: size, PointerToRawData: header, PointerToRelocations: header + size, NumberOfRelocations: 1,
			Characteristics: pe.IMAGE_SCN_CNT_INITIALIZED_DATA | pe.IMAGE_SCN_MEM_READ},
		directory{Entries: 1, ID: typeManifest, Offset: isDirectory | 24},
		directory{Entries: 1, ID: 1, Offset: isDirectory | 48},
		directory{Entries: 1, Offset: 72},
		[4]uint32{text, uint32(len(manifest))},
		padded,
		pe.Reloc{VirtualAddress: 72, Type: 3}, // the text's address, from the start of the program: IMAGE_REL_AMD64_ADDR32NB
		pe.COFFSymbol{Name: name, SectionNumber: 1, StorageClass: 3},
		uint32(4), // no longer names
	} {
		if err := binary.Write(&out, binary.LittleEndian, part); err != nil {
			log.Fatal(err)
		}
	}
	if err := os.WriteFile(os.Args[1], out.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
}
