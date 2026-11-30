package wayland

// The C protocol glue is generated from the XML in protocols/ (copied from
// the upstream wayland-protocols repository, MIT licensed) and committed,
// so building needs only libwayland-client, not wayland-scanner.

//go:generate sh protocols/generate.sh
