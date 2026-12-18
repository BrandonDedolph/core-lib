// SPDX-License-Identifier: Apache-2.0

//go:build !linux

package doctor

// connectionChecks has nothing to read off Linux: no kernel log to ask what
// happened on the cable.
func connectionChecks(string) []Check { return nil }
