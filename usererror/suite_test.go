package usererror_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestUserError(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "UserError Suite")
}
