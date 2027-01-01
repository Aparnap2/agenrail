// Pure command-palette filtering (unit-tested in palette.test.mjs).

export interface PaletteCommand {
  id: string;
  label: string;
  hint: string;
  keywords: string;
}

export function filterCommands(commands: PaletteCommand[], query: string): PaletteCommand[] {
  const q = query.trim().toLowerCase();
  if (!q) return commands;
  const tokens = q.split(/\s+/).filter(Boolean);
  return commands.filter((cmd) => {
    const haystack = `${cmd.label} ${cmd.hint} ${cmd.keywords}`.toLowerCase();
    return tokens.every((token) => haystack.includes(token));
  });
}
