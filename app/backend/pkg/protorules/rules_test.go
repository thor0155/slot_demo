// Package protorules checks that the messages generated into pkg/pb carry
// the field rules of proto/ (protovalidate), which go-framework grpcserver
// enforces. It lives outside pkg/pb, which buf generate empties first.
package protorules_test

import (
	"testing"

	commonv1 "slotdemo/pkg/pb/slotdemo/common/v1"

	"buf.build/go/protovalidate"
	"github.com/stretchr/testify/assert"
)

func TestPageRequestRules(t *testing.T) {
	cases := []struct {
		name string
		req  *commonv1.PageRequest
		ok   bool
	}{
		{"defaults", &commonv1.PageRequest{}, true},
		{"a page", &commonv1.PageRequest{Page: 3, Size: 100}, true},
		{"negative page", &commonv1.PageRequest{Page: -1}, false},
		{"size over 100", &commonv1.PageRequest{Size: 101}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := protovalidate.Validate(tc.req)
			if tc.ok {
				assert.NoError(t, err)
			} else {
				assert.Error(t, err)
			}
		})
	}
}
