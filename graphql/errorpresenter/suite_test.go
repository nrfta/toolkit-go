package errorpresenter_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestErrorPresenter(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "ErrorPresenter Suite")
}
