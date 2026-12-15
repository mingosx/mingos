package e

// Color is a closed set of values.
//
//mingos:enum
type Color string

const (
	Red   Color = "red"
	Green Color = "green"
	label       = "not a Color: an untyped constant in the same block does not count"
)

// Shade is another name for Color.
type Shade = Color

// Violet is declared through the alias: it is a Color and counts.
const Violet Shade = "violet"

// Plain is an ordinary string type, not marked: switches on it are free.
type Plain string

const (
	P1 Plain = "p1"
	P2 Plain = "p2"
)

var _ = label
