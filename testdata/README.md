# Test Data

This directory contains test fixtures for dirpurge tests.

## Structure

- `fixtures/` - Static files used in tests (package.json samples, etc.)
- Tests create temporary directory structures using `t.TempDir()` for file system operations

## Usage

Tests should use `t.TempDir()` for creating temporary directory structures to ensure:
- Isolation between tests
- Automatic cleanup after tests
- No side effects on the file system
