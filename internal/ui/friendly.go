package ui

import (
	"context"
	"errors"
	"net"
	"strings"
)

// friendly convierte un error en un mensaje que dice qué hacer, en palabras de tendero. El
// error técnico queda en el registro.
func friendly(err error) string {
	if err == nil {
		return ""
	}
	low := strings.ToLower(err.Error())
	var nerr net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return "Se canceló la descarga. Puedes intentarlo de nuevo cuando quieras."
	case errors.As(err, &nerr), errors.Is(err, context.DeadlineExceeded),
		has(low, "no such host", "dial tcp", "connection refused", "connection reset", "timeout", "eof", "network is unreachable", "tls"):
		return "No hay internet o la conexión está muy lenta. Tus programas siguen funcionando normal; intenta de nuevo cuando tengas buena señal."
	case has(low, "no space", "disk full", "not enough space", "espacio en disco"):
		return "El disco del equipo está lleno. Libera espacio (por ejemplo, vacía la papelera) e intenta de nuevo."
	case has(low, "access is denied", "permission denied", "being used by another process", "cierra"):
		return "Windows no dejó cambiar los archivos. Cierra el programa si está abierto e intenta de nuevo."
	case has(low, "sha256", "no coincide", "dañad", "zip"):
		return "La descarga llegó incompleta. Intenta de nuevo; si se repite, escríbenos por WhatsApp."
	}
	return err.Error() + ". Intenta de nuevo; si se repite, escríbenos por WhatsApp."
}

func has(s string, subs ...string) bool {
	for _, x := range subs {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}
