// Comando occtl-plugin: genera el plugin de opencode que expone los
// subcomandos de occtl DENTRO de la sesión de chat (estilo pi-bansos:
// comandos /occtl ... desde el prompt). El plugin es un binario pequeño
// que opencode llama; cada comando reenvía a `occtl <sub>` real.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// El plugin vive en ~/.config/opencode/plugins/occtl-plugin.js y llama a
// este binario. Lo que hacemos acá es escribir el JS + registrar el binario.

const pluginJS = `// occtl-plugin: comandos /occtl dentro de opencode (generado por occtl).
// Llama al binario occtl real con el subcomando pedido.
const { execFile } = require("node:child_process");

const OCCTL_BIN = %Q%;
const TIMEOUT_MS = 60000;

function run(args, cb) {
  execFile(OCCTL_BIN, args, { timeout: TIMEOUT_MS, maxBuffer: 4 * 1024 * 1024 }, (err, out, stderr) => {
    const text = ((out || "") + (stderr || "")).trim() || (err ? String(err.message || err) : "(sin salida)");
    cb(text);
  });
}

module.exports = (ctx) => {
  const log = (...a) => { try { ctx.log(...a); } catch {} };
  return {
    name: "occtl",
    description: "Controla el egress de opencode: /occtl status, /occtl egress warp, /occtl tor rotate, ...",
    commands: {
      "occtl": {
        description: "occtl <subcomando>: status | egress [direct|warp|tor|custom] | warp ... | tor ... | probe | doctor",
        async run({ args }) {
          const parts = String(args || "").trim().split(/\s+/).filter(Boolean);
          if (!parts.length) parts.push("status");
          return new Promise((resolve) => {
            run(parts, (text) => resolve({ text }));
          });
        },
      },
    },
  };
};
`

func main() {
	// 1. localizar occtl (mismo directorio que este plugin-gen o PATH).
	occtl := findOcctl()
	if occtl == "" {
		fatal("no se encontró el binario occtl en PATH")
	}
	// 2. escribir el plugin JS en la config de opencode.
	cfgDir := opencodeConfigDir()
	plugDir := filepath.Join(cfgDir, "plugins")
	if err := os.MkdirAll(plugDir, 0o755); err != nil {
		fatal("crear %s: %v", plugDir, err)
	}
	js := strings.ReplaceAll(pluginJS, "%Q%", quote(occtl))
	plugFile := filepath.Join(plugDir, "occtl-plugin.js")
	if err := os.WriteFile(plugFile, []byte(js), 0o644); err != nil {
		fatal("escribir %s: %v", plugFile, err)
	}
	fmt.Printf("[+] plugin escrito: %s\n", plugFile)
	fmt.Printf("[+] llama al binario: %s\n", occtl)
	fmt.Println("[+] en opencode: /occtl status, /occtl egress warp, /occtl tor rotate, /occtl probe")
	// 3. opencode.json: habilitar plugins (si no está ya).
	ensurePluginsEnabled(cfgDir)
}

func findOcctl() string {
	if exe, err := os.Executable(); err == nil {
		d := filepath.Join(filepath.Dir(exe), "occtl")
		if isFile(d) {
			return d
		}
	}
	if p, err := exec.LookPath("occtl"); err == nil {
		return p
	}
	return ""
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func opencodeConfigDir() string {
	if v := os.Getenv("OPENCODE_CONFIG_DIR"); v != "" {
		return v
	}
	if v := os.Getenv("XDG_CONFIG_HOME"); v != "" {
		return filepath.Join(v, "opencode")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "opencode")
}

func ensurePluginsEnabled(cfgDir string) {
	f := filepath.Join(cfgDir, "opencode.json")
	raw, _ := os.ReadFile(f)
	var cfg map[string]any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &cfg); err != nil {
			cfg = map[string]any{}
		}
	} else {
		cfg = map[string]any{}
	}
	// opencode carga plugins de ~/.config/opencode/plugins/*.js por defecto.
	// Dejar registro de la instalacion para diagnosticos.
	if _, ok := cfg["occtl_plugin"]; !ok {
		cfg["occtl_plugin"] = map[string]any{"installed": true, "file": "plugins/occtl-plugin.js"}
		out, _ := json.MarshalIndent(cfg, "", "  ")
		_ = os.WriteFile(f, append(out, '\n'), 0o644)
		fmt.Printf("[+] registrado en %s\n", f)
	}
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func fatal(f string, args ...any) {
	fmt.Fprintf(os.Stderr, "occtl-plugin: "+f+"\n", args...)
	os.Exit(1)
}
