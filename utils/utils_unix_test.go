//go:build unix
// +build unix

package utils

import (
	"testing"
)

func TestSourceDir(t *testing.T) {
	cases := []struct {
		file string
		want string
	}{
		{
			file: "/Users/name/go/pkg/mod/gitee.com/gbatis/gbatis@v1.2.3/utils/utils.go",
			want: "/Users/name/go/pkg/mod/gbatis.io/",
		},
		{
			file: "/go/work/proj/gbatis/utils/utils.go",
			want: "/go/work/proj/gbatis/",
		},
		{
			file: "/go/work/proj/gbatis_alias/utils/utils.go",
			want: "/go/work/proj/gbatis_alias/",
		},
		{
			file: "/go/work/proj/my.gitee.com/gbatis/gbatis@v1.2.3/utils/utils.go",
			want: "/go/work/proj/my.gitee.com/gbatis/gbatis@v1.2.3/",
		},
	}
	for _, c := range cases {
		s := sourceDir(c.file)
		if s != c.want {
			t.Fatalf("%s: expected %s, got %s", c.file, c.want, s)
		}
	}
}
