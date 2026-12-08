package s3blob

import "context"

// PutWithSHA256 uploads with a caller-chosen payload hash, so a test can
// show the bucket refuses a wrong one.
func PutWithSHA256(ctx context.Context, c *Client, key string, data []byte, sha256Hex string) error {
	return c.put(ctx, key, data, sha256Hex)
}
