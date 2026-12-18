package ui

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
)

func TestFriendly(t *testing.T) {
	cases := map[error]string{
		&net.OpError{Op: "dial", Err: errors.New("no such host")}:                                             "No hay internet",
		fmt.Errorf("descarga: %w", context.DeadlineExceeded):                                                  "No hay internet",
		errors.New("write C:\\x: There is not enough space on the disk."):                                     "disco del equipo está lleno",
		errors.New("rename: The process cannot access the file because it is being used by another process."): "Cierra el programa",
		errors.New("el archivo descargado no coincide con el catálogo"):                                       "llegó incompleta",
		errors.New("otra cosa"): "escríbenos por WhatsApp",
	}
	for err, want := range cases {
		if got := friendly(err); !strings.Contains(got, want) {
			t.Errorf("friendly(%v) = %q, quería %q", err, got, want)
		}
	}
}
