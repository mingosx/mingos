package p

// Allowed: the base comes from shared/basedir, never .local/share or AppData
// or XDG_DATA_HOME spelled out here — comments are not string literals.
var _ = share + appdata + xdg + raw + local + win2
