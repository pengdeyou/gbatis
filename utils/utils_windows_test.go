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
			file: `C:/Users/name/go/pkg/mod/gitee.com/gbatis/gbatis@v1.2.3/utils/utils.go`,
			want: `C:/Users/name/go/pkg/mod/gbatis.io/`,
		},
		{
			file: `C:/go/work/proj/gbatis/utils/utils.go`,
			want: `C:/go/work/proj/gbatis/`,
		},
		{
			file: `C:/go/work/proj/gbatis_alias/utils/utils.go`,
			want: `C:/go/work/proj/gbatis_alias/`,
		},
		{
			file: `C:/go/work/proj/my.gitee.com/gbatis/gbatis@v1.2.3/utils/utils.go`,
			want: `C:/go/work/proj/my.gitee.com/gbatis/gbatis@v1.2.3/`,
		},
	}
	for _, c := range cases {
		s := sourceDir(c.file)
		if s != c.want {
			t.Fatalf("%s: expected %s, got %s", c.file, c.want, s)
		}
	}
}
