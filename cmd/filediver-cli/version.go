package main

import "strings"

var version string

func PrettyVersion() string {
	if version == "" {
		return "development version"
	}
	return "version " + strings.TrimPrefix(version, "v")
}
