package testutil

// WithOrientation inserts an EXIF APP1 segment with the orientation tag right
// after the SOI marker of a JPEG, the way a phone tags a photo it took turned.
func WithOrientation(jpg []byte, orientation byte) []byte {
	app1 := []byte{
		0xFF, 0xE1, 0x00, 0x22, // APP1, length 34
		'E', 'x', 'i', 'f', 0, 0,
		'M', 'M', 0x00, 0x2A, 0x00, 0x00, 0x00, 0x08, // TIFF header, IFD at 8
		0x00, 0x01, // one entry
		0x01, 0x12, 0x00, 0x03, 0x00, 0x00, 0x00, 0x01, 0x00, orientation, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, // no next IFD
	}

	out := append([]byte{}, jpg[:2]...)
	out = append(out, app1...)

	return append(out, jpg[2:]...)
}
