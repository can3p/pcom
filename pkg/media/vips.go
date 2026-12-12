package media

import "github.com/davidbyttow/govips/v2/vips"

// StartVips starts libvips once per process; every image operation of pcom
// goes through it first, because the first start fixes the configuration.
//
// The operation cache is off. Images are loaded from Go byte slices, and
// libvips keys a cached load by the slice's address: once Go frees the slice
// and hands the same address to the next upload, the cache holds operations
// that read memory Go has reused, and a later image comes out unreadable or
// wrong. Every request loads new bytes, so the cache saved nothing anyway.
func StartVips() error {
	return vips.Startup(&vips.Config{
		ConcurrencyLevel: 1, // govips's own default
		MaxCacheSize:     0,
		MaxCacheMem:      0,
		MaxCacheFiles:    0,
	})
}
