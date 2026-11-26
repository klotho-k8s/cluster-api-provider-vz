/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package cloudinit

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBuild_ContainsUserDataAndLabel(t *testing.T) {
	userData := []byte("#cloud-config\nhostname: node0\n")
	data, err := Build(userData, Metadata{InstanceID: "iid-1", Hostname: "node0"})
	require.NoError(t, err)
	require.NotEmpty(t, data)

	// The NoCloud datasource keys off the CIDATA volume label; it must appear in
	// the iso9660 image.
	require.True(t, bytes.Contains(data, []byte(VolumeLabel)), "image must carry the CIDATA volume label")
	// The user-data bytes must be present verbatim.
	require.True(t, bytes.Contains(data, userData), "image must contain the user-data verbatim")
}

func TestBuild_RejectsEmptyInputs(t *testing.T) {
	_, err := Build(nil, Metadata{InstanceID: "x"})
	require.Error(t, err)

	_, err = Build([]byte("data"), Metadata{InstanceID: ""})
	require.Error(t, err)
}
