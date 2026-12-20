# occtl

Controla cómo corre tu **agente CLI** y qué red usa: una app de escritorio en
Go + **Wails v2** con un CLI (`occtl`) y subcomandos **dentro** de la sesión
de chat de opencode (estilo `pi-bansos`). Soporta varios agentes con el mismo
egress:

- **OpenCode** (`opencode2` / `opencode`)
- **pi** (badlogic/[pi-mono](https://github.com/badlogic/pi-mono), Node.js)
- **oh-my-pi** (`omp`, fork batteries-included de pi:
  [can1357/oh-my-pi](https://github.com/can1357/oh-my-pi))

Repo: <https://github.com/reaverinvoke/occtl>

> Clean-room de las *ideas* de OpenCode-Unlimited (referencia analizada, nada
> copiado): egress por modo (direct / WARP / Tor / gg / custom), router local
> HTTP→SOCKS, WARP por servicio con wgcf+wireproxy, env inyectado solo en el
> proceso del agente. Todo re-escrito en Go desde cero.

## Instalación (release v0.2.0)

Descargá el bundle de tu plataforma desde
[releases](https://github.com/reaverinvoke/occtl/releases) (trae `occtl`,
`occtl-plugin`, `README.md` y `LICENSE`):

```bash
# linux amd64 (arm64, darwin y windows.zip también disponibles)
curl -L https://github.com/reaverinvoke/occtl/releases/download/v0.2.0/occtl_0.2.0_linux_amd64.tar.gz | tar xz
install -m755 occtl occtl-plugin ~/.local/bin/    # o /usr/local/bin con sudo
occtl version
```

La **GUI** de escritorio va aparte (`occtl-gui_0.2.0_linux_amd64.tar.gz`,
compilada para linux/amd64) y necesita GTK3 + WebKit2GTK 4.1 del sistema:

```bash
# Debian 12+ / Ubuntu 24.04+
sudo apt install libgtk-3-0 libwebkit2gtk-4.1-0
tar xzf occtl-gui_0.1.0_linux_amd64.tar.gz && ./occtl-gui
```

Para otras plataformas (o si preferís compilar): `go build -o occtl ./cmd/occtl`
y para la GUI `scripts/make-gtk-prefix.sh && GTKLOCAL=/tmp/gtklocal scripts/build-gui.sh`.

## Los modos de egress

| Modo | Qué es | Qué da |
|---|---|---|
| `direct` | tu IP de ISP | funciona, expone tu casa |
| `warp` | servicio WARP propio: cuenta Cloudflare (wgcf) + túnel userspace WireGuard (wireproxy) → proxy HTTP en 127.0.0.1:puerto | IP de Cloudflare rotable, una por servicio (`salida-1`, `salida-2`, …), instancia opencode aislada por servicio |
| `tor` | Tor embebido en espacio de usuario (sin root, torrc propio bajo el estado) | circuitos rotables con NEWNYM; **el gateway de OpenCode suele rechazar exits de Tor** — queda como opción y diagnóstico |
| `gg` | proxy por-comando con [daeuniverse/gg](https://github.com/daeuniverse/gg) (ptrace, Linux) | para correr comandos sueltos por un nodo/subscription |
| `custom` | cualquier `socks5://` o `http://` tuyo | pool manual |

El **router local** (127.0.0.1:8899) es el único punto por donde sale el
agente: recibe `HTTPS_PROXY=http://127.0.0.1:8899` y el router decide a qué
upstream van los bytes (wireproxy / Tor / custom / directo). Cambiar de
egress no toca el env del agente: el router cambia de upstream.

## Agentes CLI soportados

| Agente | Binario buscado | Override de config | Runtime |
|---|---|---|---|
| `opencode` | `opencode2`, `opencode` | `opencode_bin` (legacy) o `agent_bins.opencode` | Bun |
| `pi` | `pi` | `pi_bin` o `agent_bins.pi` | Node.js |
| `oh-my-pi` | `omp`, `oh-my-pi` | `omp_bin` o `agent_bins.oh-my-pi` | Node.js |

La resolución es la misma para todos: override de config → `$PATH` →
`~/.local/bin` → `/usr/local/bin` → `/usr/bin`. El agente por defecto se
elige así: `config set agent <id>` si está, y si no el primero instalado en
el orden de la tabla (`occtl agents` lo muestra).

```bash
occtl agents                      # lista agentes y qué binario encontró
occtl run --agent pi              # abre pi con el egress activo
occtl run --agent oh-my-pi --mode warp
occtl config set agent oh-my-pi   # default persistente
occtl config set pi_bin /ruta/pi  # binario a mano
```

El env inyectado es igual para todos (`HTTPS_PROXY`, `HTTP_PROXY`,
`ALL_PROXY`, `NO_PROXY`) y para los agentes sobre Node.js se agrega además
`NODE_USE_ENV_PROXY=1` (Node ≥ 24 respeta las variables de proxy solo con
esa variable). Para casos raros, `extra_env` en el config suma variables
libres. El plugin (`occtl-plugin`) sigue siendo específico de opencode.

## Layout

```
occtl/
├── cmd/occtl/          CLI (go build -o occtl ./cmd/occtl)
├── cmd/occtl-gui/      app Wails v2 (main.go + gui.go + frontend/dist)
├── cmd/occtl-plugin/   genera ~/.config/opencode/plugins/occtl-plugin.js
├── internal/paths/     layout de archivos (binarios / estado / config)
├── internal/config/    config.json persistente + índice de servicios WARP
├── internal/xlog/      logs con rotación
├── internal/proc/      spawn/stop de procesos (grupos, pidfiles)
├── internal/egress/    backends: warp (wgcf+wireproxy), tor embebido, gg, probe
├── internal/router/    router HTTP local → upstream (SOCKS5 handshake propio)
├── internal/ocman/     registro de agentes + localizar binarios + env (proxy + XDG aislado)
└── internal/app/       orquestación compartida por GUI y CLI
```

## Binarios externos (no se distribuyen con occtl)

Ponelos en `./bin` (o `~/.local/share/occtl/bin`, o `$OCCTL_BIN`):

- `wgcf` — registra cuentas WARP (Cloudflare API). github.com/ViRb3/wgcf
- `wireproxy` — WireGuard userspace con proxy HTTP local. github.com/pufferffish/wireproxy
- `tor` — Tor standalone (torproject.org). El modo `tor` lo lanza con su
  propio torrc/data dir bajo `~/.local/state/occtl/tor`, sin root.
- `gg` — github.com/daeuniverse/gg (Linux, para `occtl gg run ...`).

Ningún binario viene del repo: bajás los que quieras usar y occtl los
encuentra. `occtl doctor` te dice qué falta.

## Uso

### CLI

```bash
occtl run --mode warp --warp salida-1     # abre el agente por ese WARP
occtl run --mode tor
occtl run --agent pi --dry-run            # ver qué abriría sin abrir
occtl agents                              # agentes soportados + binarios
occtl egress warp salida-2                # cambia el modo persistente
occtl warp init                            # crea salida-1..3 (cuentas nuevas)
occtl warp list / start / stop / rotate / status
occtl tor on / off / rotate / status
occtl gg run --node ss://... curl https://cloudflare.com/cdn-cgi/trace
occtl probe                                # IP de egress actual
occtl status / doctor / logs / config
```

### GUI (Wails v2)

```bash
wails build        # o: go build -o occtl-gui ./cmd/occtl-gui (ver abajo)
./occtl-gui
```

Selector de agente (opencode / pi / oh-my-pi), panel de egress, tabla de
servicios WARP, Tor, logs, doctor y config.

### Subcomandos dentro de opencode

```bash
occtl-plugin       # escribe ~/.config/opencode/plugins/occtl-plugin.js
```

y dentro del chat de opencode:

```
/occtl status
/occtl egress warp salida-2
/occtl tor rotate
/occtl probe
```

El plugin reenvía al binario `occtl` real, así que todo lo del CLI está
disponible sin salir de la sesión.

## Por qué WARP y no Tor (medido por la referencia y confirmado por la comunidad)

El gateway de OpenCode rechaza exits de Tor pero acepta IPs de Cloudflare
WARP. WARP no es anonimato: Cloudflare ve tu tráfico; solo cambia la IP que
ve el sitio destino. Dos servicios WARP = dos pozos separados de cuota
(IPv6 /64 distinta cada uno). Todos son Cloudflare: un bloqueo de rango los
afecta a todos; diversidad real = otro proveedor, proxies custom o ISP.

## Estado y secretos

Todo lo escribible vive en `~/.local/state/occtl/` (`$OCCTL_STATE`):
config.json, índice de WARP, cuentas wgcf (claves privadas WireGuard, 0600),
tor-data, logs. Nada de eso va al repo (ver `.gitignore`).

## Desarrollo

```bash
go build ./... && go vet ./... && go test ./...
go build -o occtl ./cmd/occtl
```

Wails: `wails doctor` para dependencias de plataforma (Linux: gtk3 y
webkit2gtk-4.0/4.1). El frontend es vanilla JS/CSS sin build step, así que
`go build ./cmd/occtl-gui` también compila la app completa con el
`//go:embed frontend/dist`.

## Licencia

MIT.

## Build de la GUI sin gtk/webkit instalados (sandbox)

`scripts/build-gui.sh` reproduce el build que se verificó en el sandbox:
extrae los .dev de gtk3/webkit2gtk a un prefijo local (`/tmp/gtklocal`),
shimea pkg-config 4.1→4.0 y compila con `-tags desktop,production`. Para
ejecutarla sin `libwebkit2gtk` del sistema, `scripts/webkit-spawn-shim.c`
es un shim `LD_PRELOAD` (compilarlo con `gcc -shared -fPIC`) que redirige el
spawn de los procesos auxiliares de WebKit al prefijo local: con
`LD_PRELOAD=shim.so WEBKIT_SHIM_BASE=/tmp/gtklocal/usr ./occtl-gui` la
ventana corre completa en un sandbox sin webkit del sistema (verificado en
Xvfb). En una máquina normal no hace falta nada de esto: `wails build` o
`go build -tags desktop,production ./cmd/occtl-gui`.
