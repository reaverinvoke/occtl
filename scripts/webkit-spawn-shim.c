// webkit-spawn-shim.c — redirige el exec de los procesos auxiliares de
// WebKitGTK (WebKitNetworkProcess, WebKitWebProcess, WebKitGPUProcess) desde
// /usr/lib/x86_64-linux-gnu/webkit2gtk-4.1/ hacia una copia local extraída de
// los .deb (por ej. /tmp/gtklocal/usr/lib/x86_64-linux-gnu/webkit2gtk-4.1/).
//
// Uso: gcc -shared -fPIC -o shim.so webkit-spawn-shim.c -ldl
//      LD_PRELOAD=shim.so WEBKIT_SHIM_BASE=/tmp/gtklocal/usr ./occtl-gui
//
// Solo afecta al proceso que lo precarga (la GUI); no toca el sistema.
#define _GNU_SOURCE
#include <dlfcn.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <spawn.h>
#include <unistd.h>

static const char *OLD_BASE = "/usr/lib/x86_64-linux-gnu/webkit2gtk-4.1/";
static char new_path[512];

static const char *remap(const char *path) {
	const char *base = getenv("WEBKIT_SHIM_BASE");
	if (!base || !base[0]) base = "/tmp/gtklocal/usr";
	if (path && strncmp(path, OLD_BASE, strlen(OLD_BASE)) == 0) {
		snprintf(new_path, sizeof new_path, "%s/lib/x86_64-linux-gnu/webkit2gtk-4.1/%s",
			base, path + strlen(OLD_BASE));
		return new_path;
	}
	return path;
}

int execve(const char *path, char *const argv[], char *const envp[]) {
	static int (*real_execve)(const char *, char *const[], char *const[]);
	if (!real_execve) real_execve = dlsym(RTLD_NEXT, "execve");
	return real_execve(remap(path), argv, envp);
}

int execvp(const char *file, char *const argv[]) {
	static int (*real_execvp)(const char *, char *const[]);
	if (!real_execvp) real_execvp = dlsym(RTLD_NEXT, "execvp");
	/* execvp no recibe path absoluto de webkit: pasar tal cual */
	return real_execvp(file, argv);
}

int posix_spawn(pid_t *pid, const char *path,
	const posix_spawn_file_actions_t *fa,
	const posix_spawnattr_t *attr,
	char *const argv[], char *const envp[]) {
	static int (*real_spawn)(pid_t *, const char *,
		const posix_spawn_file_actions_t *, const posix_spawnattr_t *,
		char *const[], char *const[]);
	if (!real_spawn) real_spawn = dlsym(RTLD_NEXT, "posix_spawn");
	return real_spawn(pid, remap(path), fa, attr, argv, envp);
}
