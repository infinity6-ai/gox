package urlz

import (
	"fmt"
	"net/url"

	"github.com/infinity6-ai/gox/commonz/errorz"
	"github.com/infinity6-ai/gox/commonz/pathz"
)

// http(s)://aaa....
// file:/tmp/x , file:///tmp/x
// unix:/tmp/socket
// gs://bla/ble

type Url struct {
	Scheme   string
	User     string
	Password string
	Host     string
	Port     string
	Path     *pathz.Path
	Query    string
	Fragment string
}

func (u *Url) JoinPathString(others ...string) (*Url, error) {
	paths := make([]*pathz.Path, len(others))
	for i, other := range others {
		p, err := pathz.Parse(other)
		if err != nil {
			return nil, fmt.Errorf("error parsing path %d: %s, %w", i, other, err)
		}
		paths[i] = p
	}
	return u.JoinPath(paths...)
}

func (u *Url) MustJoinPathString(others ...string) *Url {
	paths := make([]*pathz.Path, len(others))
	for i, other := range others {
		paths[i] = pathz.MustParse(other)
	}
	return u.MustJoinPath(paths...)
}

func (u *Url) MustJoinPath(others ...*pathz.Path) *Url {
	ret, err := u.JoinPath(others...)
	errorz.Check(err)
	return ret
}

func MustParse(urlStr string) *Url {
	ret, err := Parse(urlStr)
	errorz.Check(err)
	return ret
}

func Parse(urlStr string) (*Url, error) {
	u, err := url.Parse(urlStr)
	if err != nil {
		return nil, fmt.Errorf("error parseing url: %s, %w", urlStr, err)
	}
	provider, err := getProvider(u.Scheme)
	if err != nil {
		return nil, err
	}
	ret, err := provider.Parser(u)
	if err != nil {
		return nil, err
	}
	err = provider.Validation(ret)
	if err != nil {
		return nil, err
	}
	return ret, err
}

func (u *Url) ToString() (string, error) {
	provider, err := getProvider(u.Scheme)
	if err != nil {
		return "", err
	}
	err = provider.Validation(u)
	if err != nil {
		return "", err
	}
	return provider.ToString(u), nil
}

func (u *Url) String() string {
	s, err := u.ToString()
	errorz.Check(err)
	return s
}

func (u *Url) Clone() *Url {
	return &Url{
		Scheme:   u.Scheme,
		User:     u.User,
		Password: u.Password,
		Host:     u.Host,
		Port:     u.Port,
		Path:     u.Path.Clone(),
		Query:    u.Query,
		Fragment: u.Fragment,
	}
}

// IsBaseOf checks if the current URL (u) is a base for the provided 'other' URL.
// It is considered a base if:
// 1. The Scheme, User, Password, Host, and Port are identical.
// 2. The Path of 'u' is a base of 'other.Path' (as determined by pathz.IsBaseOf).
// Query and Fragment are not considered in this check.
func (u *Url) IsBaseOf(other *Url) bool {
	if u.Scheme != other.Scheme {
		return false
	}
	if u.User != other.User {
		return false
	}
	if u.Password != other.Password {
		return false
	}
	if u.Host != other.Host {
		return false
	}
	if u.Port != other.Port {
		return false
	}
	basePath := u.Path
	if basePath == nil {
		basePath = pathz.MustParse("/")
	}
	otherPath := other.Path
	if otherPath == nil {
		otherPath = pathz.MustParse("/")
	}
	return basePath.IsBaseOf(otherPath)
}

func (u *Url) JoinPath(others ...*pathz.Path) (*Url, error) {
	basePath := u.Path
	if basePath == nil {
		basePath = pathz.MustParse("/")
	}
	p, err := basePath.Join(others...)
	if err != nil {
		err = fmt.Errorf("%w: error joining path to url %s: %s", err, u, others)
	}
	var ret *Url
	if p != nil {
		ret = u.Clone()
		ret.Path = p
	}
	return ret, err
}
