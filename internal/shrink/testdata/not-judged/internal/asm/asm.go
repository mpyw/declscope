// Package asm holds assembly that every build includes, which may name any
// symbol of the package, so nothing is said. One file for all architectures
// keeps it out of IgnoredFiles, so OtherFiles alone skips the package.
package asm

func Unused() {}
