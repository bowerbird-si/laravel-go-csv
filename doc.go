// Package csv implements the framework-free core of League CSV 9.31.1.
//
// Use NewReaderFromString for replayable data and NewStreamReader for a
// single traversal. Reader and Writer use PHP CSV controls by default.
// Set the escape to an empty string for doubled-enclosure RFC 4180 CSV.
// Attach EscapeFormula to a writer when preparing spreadsheet exports
// that include untrusted values.
package csv
