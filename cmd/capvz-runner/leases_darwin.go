//go:build darwin

/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package main

import (
	"bufio"
	"net"
	"os"
	"strconv"
	"strings"
)

// leaseFile is the macOS DHCP lease database written by the shared-networking
// bootpd that backs Virtualization.framework's NAT. The runner matches its VM's
// MAC against the hw_address entries to discover the guest IP. This is
// best-effort: the lease appears only after the guest has requested DHCP.
const leaseFile = "/var/db/dhcpd_leases"

// leasesForMAC returns the IP addresses leased to the given MAC, parsed from the
// macOS DHCP lease database. The database stores records like:
//
//	{
//	  name=ubuntu
//	  ip_address=192.168.64.4
//	  hw_address=1,52:54:0:ab:cd:ef
//	  lease=0x...
//	}
//
// MAC octets in the file may drop a leading zero (e.g. "0" for "00"), so the
// comparison is done octet-by-octet as parsed hex rather than by string.
func leasesForMAC(macStr string) []string {
	want, err := net.ParseMAC(macStr)
	if err != nil {
		return nil
	}
	f, err := os.Open(leaseFile)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()

	var ips []string
	var curIP string
	var curMACMatches bool

	flush := func() {
		if curMACMatches && curIP != "" {
			ips = append(ips, curIP)
		}
		curIP = ""
		curMACMatches = false
	}

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case line == "{":
			curIP = ""
			curMACMatches = false
		case line == "}":
			flush()
		case strings.HasPrefix(line, "ip_address="):
			curIP = strings.TrimPrefix(line, "ip_address=")
		case strings.HasPrefix(line, "hw_address="):
			// value is "<type>,<mac>"
			v := strings.TrimPrefix(line, "hw_address=")
			if i := strings.IndexByte(v, ','); i >= 0 {
				v = v[i+1:]
			}
			curMACMatches = macEqual(want, v)
		}
	}
	return ips
}

// macEqual compares a parsed MAC with a lease-file MAC string octet-by-octet,
// tolerating dropped leading zeros.
func macEqual(want net.HardwareAddr, leaseMAC string) bool {
	parts := strings.Split(leaseMAC, ":")
	if len(parts) != len(want) {
		return false
	}
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 16, 8)
		if err != nil {
			return false
		}
		if byte(n) != want[i] {
			return false
		}
	}
	return true
}
