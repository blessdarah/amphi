// Package adapter holds the small adapters between modules: where a consumer's port (declared
// in its own ports.go) doesn't match the method shape a provider offers on its Directory.
//
// Rules (LLD README, "Ports are defined by the consumer"):
//   - one file per consuming module, named after it (curriculum.go adapts for curriculum);
//   - each constructor takes exactly what it reads, usually another module's *Directory, and
//     returns the consumer's port;
//   - adapters read Directories (read-only, no access checks, called inside the caller's Tx),
//     never another module's Service or Store. The one exception is StaffRoles, the single
//     cross-module write;
//   - when a Directory already has the port's exact methods, pass the Directory directly and
//     add nothing here (e.g. *student.Directory is fee.StudentDirectory, programme.Students,
//     institution.Students and orgunit.StudentCounter; *orgunit.Directory is course.Departments
//     and programme.Departments).
//
// internal/server builds the Directories first, then the services with these adapters.
package adapter
