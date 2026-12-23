package staticfiles

// IsNotFoundForTest exposes isNotFound to the external tests.
func IsNotFoundForTest(err error) bool { return isNotFound(err) }
