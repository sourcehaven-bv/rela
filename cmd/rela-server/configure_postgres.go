//go:build postgres && !memorybackend && !sqlite

package main

const configEditingRefusalPostgres = "the postgres build runs as several nodes; " +
	"a save on one would change the schema under the others"
