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
			file: `C:/Users/name/go/pkg/mod/gitee.com/gobatis/gobatis@v1.2.3/utils/utils.go`,
			want: `C:/Users/name/go/pkg/mod/gobatis.io/`,
		},
		{
			file: `C:/go/work/proj/gobatis/utils/utils.go`,
			want: `C:/go/work/proj/gobatis/`,
		},
		{
			file: `C:/go/work/proj/gobatis_alias/utils/utils.go`,
			want: `C:/go/work/proj/gobatis_alias/`,
		},
		{
			file: `C:/go/work/proj/my.gitee.com/gobatis/gobatis@v1.2.3/utils/utils.go`,
			want: `C:/go/work/proj/my.gitee.com/gobatis/gobatis@v1.2.3/`,
		},
	}
	for _, c := range cases {
		s := sourceDir(c.file)
		if s != c.want {
			t.Fatalf("%s: expected %s, got %s", c.file, c.want, s)
		}
	}
}
