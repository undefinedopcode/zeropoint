//go:build linux

package wayland

// The C protocol glue is generated from the XML in protocols/ (copied from
// the upstream wayland-protocols repository, MIT licensed) and committed,
// so building needs only libwayland-client, not wayland-scanner.
// appmenu.xml is KDE's (plasma-wayland-protocols, LGPL-2.1-or-later, as
// its header and the generated glue say).

//go:generate sh protocols/generate.sh
