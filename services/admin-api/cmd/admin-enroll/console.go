package main

import (
	"io"

	"github.com/ch0c01dxyz/umnia/services/admin-api/internal/physicalconsole"
)

func openLocalConsole() (io.WriteCloser, error) {
	return physicalconsole.Open()
}
