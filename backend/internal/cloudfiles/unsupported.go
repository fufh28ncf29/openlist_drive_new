//go:build !windows || !amd64

package cloudfiles

func Available() bool { return false }

func Connect(dir, id string, create bool, fetch Fetch) (Root, error) {
	return nil, ErrUnavailable
}
