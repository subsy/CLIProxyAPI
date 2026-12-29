package auth

import (
	internalconfig "github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

// Routing strategy names accepted in routing.strategy.
const (
	RoutingStrategyRoundRobin         = "round-robin"
	RoutingStrategyWeightedRoundRobin = "weighted-round-robin"
	RoutingStrategyFillFirst          = "fill-first"
	RoutingStrategyResetSoonest       = "reset-soonest"
)

// NormalizeRoutingStrategy maps a configured strategy name or alias to its canonical name.
// An empty value means the default round-robin; unknown values report false.
func NormalizeRoutingStrategy(strategy string) (string, bool) {
	return internalconfig.NormalizeRoutingStrategy(strategy)
}

// AuthPriority returns the routing priority tier of a credential; higher tiers are tried first.
func AuthPriority(auth *Auth) int { return authPriority(auth) }
