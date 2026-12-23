//go:build race

package sim_test

// Spec 0003 item 35: under the race detector the determinism test drops to 50 seeds.
const determinismSeeds = 50
