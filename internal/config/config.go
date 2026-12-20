// Package config carga y guarda la configuración de occtl (JSON en el
// directorio de estado). Todo lo mutable vive bajo STATE, nunca junto al
// binario, para que la instalación pueda ser de solo lectura.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"occtl/internal/paths"
)

// Mode es el modo de egress activo.
type Mode string

const (
	ModeDirect Mode = "direct" // salida por la IP del ISP
	ModeWarp   Mode = "warp"   // servicio WARP propio (wgcf + wireproxy)
	ModeGG     Mode = "gg"     // proxy por comando vía gg (daeuniverse/gg)
	ModeTor    Mode = "tor"    // Tor embebido
	ModeCustom Mode = "custom" // proxy manual socks5:// o http://
)

// WarpService describe un servicio WARP independiente: cuenta, perfil,
// wireproxy en su propio puerto y entorno aislado de opencode.
type WarpService struct {
	Name    string    `json:"name"`    // [a-z0-9][a-z0-9-]{0,31}
	Port    int       `json:"port"`    // puerto HTTP local de wireproxy
	Account string    `json:"account"` // wgcf-account.toml relativo al servicio
	Profile string    `json:"profile"` // wgcf-profile.conf
	Created time.Time `json:"created"`
}

// Config es el estado persistente completo.
type Config struct {
	Version     int    `json:"version"`
	Mode        Mode   `json:"mode"`
	WarpDefault string `json:"warp_default"` // servicio por defecto
	CustomProxy string `json:"custom_proxy"` // socks5:// o http:// manual
	TorSocks    int    `json:"tor_socks"`    // puerto SOCKS del Tor embebido
	TorControl  int    `json:"tor_control"`  // puerto de control Tor
	TorOrPort   int    `json:"tor_or_port"`  // ORPort (relay no-exit)
	RouterPort  int    `json:"router_port"`  // router HTTP local
	OpenCodeBin string `json:"opencode_bin"` // legacy: override del binario opencode (ver agent_bins)
	// Soporte multi-agente: el mismo egress sirve para opencode, pi y oh-my-pi.
	Agent     string            `json:"agent,omitempty"`      // agente default: opencode|pi|oh-my-pi
	AgentBins map[string]string `json:"agent_bins,omitempty"` // override de binarios por agente (id → ruta)
	ExtraEnv  map[string]string `json:"extra_env,omitempty"`  // env adicional para el agente
	// Fallback: si el egress activo falla al abrir opencode, caer a direct.
	FallbackDirect bool      `json:"fallback_direct"`
	LastEgressIP   string    `json:"last_egress_ip,omitempty"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// Default devuelve la configuración por defecto.
func Default() *Config {
	return &Config{
		Version:        1,
		Mode:           ModeDirect,
		WarpDefault:    "salida-1",
		TorSocks:       9050,
		TorControl:     9051,
		TorOrPort:      0, // auto
		RouterPort:     8899,
		FallbackDirect: true,
	}
}

// File es la ruta del archivo de configuración.
func File() string { return filepath.Join(paths.StateRoot(), "config.json") }

// Load lee la configuración; si no existe devuelve Default sin error.
func Load() (*Config, error) {
	raw, err := os.ReadFile(File())
	if err != nil {
		if os.IsNotExist(err) {
			return Default(), nil
		}
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, err
	}
	// Sanitizar puertos imposibles tras una edición manual.
	if c.RouterPort <= 0 {
		c.RouterPort = 8899
	}
	if c.TorSocks <= 0 {
		c.TorSocks = 9050
	}
	if c.TorControl <= 0 {
		c.TorControl = 9051
	}
	return &c, nil
}

// Save escribe la configuración a disco.
func (c *Config) Save() error {
	c.UpdatedAt = time.Now()
	_ = paths.Ensure()
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(File(), append(raw, '\n'), 0o600)
}

// WarpServices carga el índice de servicios WARP.
func WarpServices() ([]WarpService, map[string]*WarpService) {
	raw, err := os.ReadFile(paths.WarpIndex())
	if err != nil {
		return nil, map[string]*WarpService{}
	}
	var idx struct {
		Version  int           `json:"version"`
		Services []WarpService `json:"services"`
	}
	if json.Unmarshal(raw, &idx) != nil {
		return nil, map[string]*WarpService{}
	}
	m := map[string]*WarpService{}
	for i := range idx.Services {
		m[idx.Services[i].Name] = &idx.Services[i]
	}
	return idx.Services, m
}

// SaveWarpServices guarda el índice de servicios WARP.
func SaveWarpServices(services []WarpService, defaultName string) error {
	if err := os.MkdirAll(paths.WarpRoot(), 0o700); err != nil {
		return err
	}
	idx := struct {
		Version  int           `json:"version"`
		Default  string        `json:"default"`
		Services []WarpService `json:"services"`
	}{1, defaultName, services}
	raw, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(paths.WarpIndex(), append(raw, '\n'), 0o600)
}

// RouterURL devuelve la URL del router local (solo HTTP hacia arriba).
func (c *Config) RouterURL() string {
	return "http://127.0.0.1:" + strconv.Itoa(c.RouterPort)
}

// SetAgentBin fija el override de binario de un agente ("" lo saca).
func (c *Config) SetAgentBin(id, path string) {
	if c.AgentBins == nil {
		c.AgentBins = map[string]string{}
	}
	if path == "" {
		delete(c.AgentBins, id)
		return
	}
	c.AgentBins[id] = path
}

// TorSocksURL del Tor embebido.
func (c *Config) TorSocksURL() string {
	return "socks5h://127.0.0.1:" + strconv.Itoa(c.TorSocks)
}

// ResolveMode devuelve el modo efectivo cuando el pedido es "auto"/vacío.
func (c *Config) ResolveMode(m Mode) Mode {
	switch m {
	case "", "auto":
		return c.Mode
	}
	return m
}
