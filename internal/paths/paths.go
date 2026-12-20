// Package paths centraliza el layout de archivos de occtl.
//
// Dos raíces, como en un paquete instalado: BINARIES es de solo lectura
// (wgcf, wireproxy, tor, gg que el usuario provee) y STATE es escribible,
// por usuario, con las cuentas WARP (que contienen claves privadas de
// WireGuard) y los logs.
package paths

import (
	"os"
	"path/filepath"
)

// BinDir devuelve el directorio de binarios embebidos/externos.
// Orden de búsqueda: $OCCTL_BIN, ./bin, ~/.local/share/occtl/bin.
func BinDir() string {
	if v := os.Getenv("OCCTL_BIN"); v != "" {
		return v
	}
	// Directorio del ejecutable (build instalado).
	if exe, err := os.Executable(); err == nil {
		d := filepath.Join(filepath.Dir(exe), "bin")
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			return d
		}
	}
	// Relativo al repo durante desarrollo.
	if st, err := os.Stat("bin"); err == nil && st.IsDir() {
		return "bin"
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "occtl", "bin")
}

// StateRoot es la raíz escribible de estado ($OCCTL_STATE o XDG_STATE_HOME/occtl).
func StateRoot() string {
	if v := os.Getenv("OCCTL_STATE"); v != "" {
		return v
	}
	if v := os.Getenv("XDG_STATE_HOME"); v != "" {
		return filepath.Join(v, "occtl")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "occtl")
}

// ConfigRoot es la raíz de config ($OCCTL_CONFIG o XDG_CONFIG_HOME/occtl).
func ConfigRoot() string {
	if v := os.Getenv("OCCTL_CONFIG"); v != "" {
		return v
	}
	if v := os.Getenv("XDG_CONFIG_HOME"); v != "" {
		return filepath.Join(v, "occtl")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "occtl")
}

// Ensure crea los directorios base y devuelve StateRoot.
func Ensure() string {
	for _, d := range []string{StateRoot(), ConfigRoot(), filepath.Join(StateRoot(), "logs")} {
		_ = os.MkdirAll(d, 0o755)
	}
	return StateRoot()
}

// LogFile devuelve la ruta del log principal de occtl.
func LogFile() string { return filepath.Join(StateRoot(), "logs", "occtl.log") }

// WarpRoot es el directorio de servicios WARP.
func WarpRoot() string { return filepath.Join(StateRoot(), "warp") }

// WarpIndex es el índice JSON de servicios WARP.
func WarpIndex() string { return filepath.Join(WarpRoot(), "services.json") }

// TorRoot es el directorio de datos del Tor embebido.
func TorRoot() string { return filepath.Join(StateRoot(), "tor") }

// Torrc es el torrc del Tor embebido (gestionado por occtl).
func Torrc() string { return filepath.Join(TorRoot(), "torrc") }

// TorLog es el log del Tor embebido.
func TorLog() string { return filepath.Join(TorRoot(), "tor.log") }

// TorMeta guarda el PID y puertos del Tor embebido.
func TorMeta() string { return filepath.Join(TorRoot(), "tor.json") }

// RouterLog es el log del router local.
func RouterLog() string { return filepath.Join(StateRoot(), "logs", "router.log") }

// RouterMeta guarda el estado del router local.
func RouterMeta() string { return filepath.Join(StateRoot(), "logs", "router.json") }

// EgressProbe guarda el último egress IP observado.
func EgressProbe() string { return filepath.Join(StateRoot(), "egress.json") }

// SessionEnvBase es la raíz de entornos aislados por sesión/egress.
func SessionEnvBase() string { return filepath.Join(StateRoot(), "sessions") }

// OpencodeConfigDir es la config de opencode (~/.config/opencode).
func OpencodeConfigDir() string {
	if v := os.Getenv("OPENCODE_CONFIG_DIR"); v != "" {
		return v
	}
	if v := os.Getenv("XDG_CONFIG_HOME"); v != "" {
		return filepath.Join(v, "opencode")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "opencode")
}
