package contract

// Breaks: a contract imports no component's internal packages, not even its own.
import "sample.invalid/layout/alpha/internal/a" // want

func Use() { a.Run() }
