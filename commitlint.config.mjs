// Conventional Commits without a scope, and no co-author trailers (CLAUDE.md, Commits).
export default {
  extends: ['@commitlint/config-conventional'],
  rules: {
    'scope-empty': [2, 'always'],
    'type-enum': [2, 'always', ['feat', 'fix', 'refactor', 'perf', 'test', 'docs', 'build', 'ci', 'chore', 'revert']],
    'trailer-exists': [2, 'never', 'Co-authored-by:'],
    'header-max-length': [2, 'always', 72],
  },
}
