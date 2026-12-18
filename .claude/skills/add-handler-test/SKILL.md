---
name: add-handler-test
description: Scaffold a handler test file for a new Gin handler in internal/adapter/inbound/http/handler/, following the black-box fake pattern used in this service (testhelpers_test.go, mock service interfaces via inline fakes, table-driven subtests). Invoke with the handler file path as the argument.
---

Given a handler file path as the argument (e.g.
`internal/adapter/inbound/http/handler/foo.go`):

1. Read the handler file to identify:
   - the handler struct name and its service dependencies (the port interfaces it holds);
   - all exported handler methods and their HTTP verbs/paths (from the Swaggo `@Router`
     annotation or the method signature);
   - the response shapes (success struct, problem+json error codes).

2. Read `internal/adapter/inbound/http/handler/testhelpers_test.go` to understand:
   - how the test router is constructed (`newTestRouter`, `newTestServer`);
   - how fake services are injected;
   - helper functions for asserting problem+json responses.

3. Read one adjacent `*_test.go` file (e.g. `inbox_test.go`) as a style reference for:
   - table-driven subtests (`for _, tc := range tests { t.Run(tc.name, ...) }`);
   - fake service struct pattern (inline struct with function fields per interface method);
   - request construction and response assertion patterns.

4. Generate `foo_test.go` with:
   - package declaration: `package handler_test` (black-box, matches the pattern);
   - a fake service struct implementing the port interface(s) used by the handler;
   - table-driven subtests covering at minimum:
     - happy path (200/201/204 as appropriate);
     - missing/invalid request body or path param (400);
     - resource not found (404, where the handler returns one);
     - service error mapped to 500;
     - auth/role check bypassed in test (the test router injects a fake identity);
   - assertions using `testify/assert` and `testify/require` consistent with the
     existing tests.

5. After generating, remind the user to run `make test-unit` to verify the new tests pass
   and `make swag-check` if any Swaggo annotations were added.
