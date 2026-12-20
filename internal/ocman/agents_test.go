package ocman

import "testing"

// TestAgentRegistry: ids y config keys únicos, opencode primero (default
// histórico) y los tres agentes presentes.
func TestAgentRegistry(t *testing.T) {
	seen, keys := map[string]bool{}, map[string]bool{}
	for i, ag := range Agents {
		if seen[ag.ID] {
			t.Fatalf("id duplicado en el registro: %s", ag.ID)
		}
		if keys[ag.ConfigKey] {
			t.Fatalf("config key duplicada: %s", ag.ConfigKey)
		}
		seen[ag.ID], keys[ag.ConfigKey] = true, true
		if len(ag.BinNames) == 0 {
			t.Fatalf("agente %s sin nombres de binario", ag.ID)
		}
		if i == 0 && ag.ID != "opencode" {
			t.Fatalf("opencode debe ser el primer agente (default), es %s", ag.ID)
		}
	}
	for _, want := range []string{"opencode", "pi", "oh-my-pi"} {
		if _, ok := AgentByID(want); !ok {
			t.Fatalf("agente %s no está en el registro", want)
		}
	}
	if _, ok := AgentByID("no-existe"); ok {
		t.Fatal("AgentByID devolvió ok para un id inexistente")
	}
}

// TestResolveAgentFallback: sin agentes instalados, resolver "" cae al
// primero del registro (opencode) con bin vacío; resolver un id conocido
// devuelve ese agente aunque su binario no exista.
func TestResolveAgentFallback(t *testing.T) {
	ag, bin := ResolveAgent("")
	if bin == "" && ag.ID != "opencode" {
		t.Fatalf("sin binarios, el default debe ser opencode, got %s", ag.ID)
	}
	ag2, _ := ResolveAgent("pi")
	if ag2.ID != "pi" {
		t.Fatalf("ResolveAgent(pi) devolvió %s", ag2.ID)
	}
	if _, ok := AgentByID(Agents[1].ConfigKey); ok {
		t.Fatal("AgentByID debe recibir ids, no config keys")
	}
}

// TestAgentsStatus: el estado para UI tiene una entrada por agente.
func TestAgentsStatus(t *testing.T) {
	st := AgentsStatus()
	if len(st) != len(Agents) {
		t.Fatalf("AgentsStatus devolvió %d, esperaba %d", len(st), len(Agents))
	}
	for _, s := range st {
		if s["id"] == "" || s["config_key"] == "" {
			t.Fatalf("entrada incompleta: %v", s)
		}
	}
}
