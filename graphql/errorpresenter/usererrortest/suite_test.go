package usererrortest_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestUserErrorTest(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "UserErrorTest Suite")
}
