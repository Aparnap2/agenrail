import { test } from 'node:test';
import assert from 'node:assert/strict';
import { filterCommands } from './palette.ts';

const commands = [
  { id: 'triage', label: 'Morning Triage', hint: 'dashboard', keywords: 'home queue' },
  { id: 'client-acme', label: 'Client: Acme Corp', hint: 'open drawer', keywords: 'acme slug-acme' },
  { id: 'approve-1', label: 'Approve pending: messaging.send', hint: 'approval', keywords: 'approve messaging' },
];

test('empty query returns all commands', () => {
  assert.equal(filterCommands(commands, '').length, 3);
});

test('filters by token across label and keywords', () => {
  const result = filterCommands(commands, 'acme');
  assert.equal(result.length, 1);
  assert.equal(result[0].id, 'client-acme');
});

test('multi-token queries require every token', () => {
  assert.equal(filterCommands(commands, 'approve messaging').length, 1);
  assert.equal(filterCommands(commands, 'approve acme').length, 0);
});

test('matching is case-insensitive', () => {
  assert.equal(filterCommands(commands, 'TRIAGE').length, 1);
});
