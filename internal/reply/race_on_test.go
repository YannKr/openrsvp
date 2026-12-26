//go:build race

package reply

// lessForRace makes the long texts of the tests shorter, because the race
// detector makes some of the work 30 times slower on a small computer.
const lessForRace = 8
