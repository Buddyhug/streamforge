import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const root = resolve(fileURLToPath(new URL('..', import.meta.url)));
const roadmapPath = resolve(root, 'docs', 'IMPLEMENTATION_PLAN.md');
const roadmap = readFileSync(roadmapPath, 'utf8');
const items = [...roadmap.matchAll(/^- \[([ xX])\] \*\*(?:Phase \d+ )?([^:*]+?)(?::[^*]*)?\*\*/gm)];
const completed = items.filter(([, state]) => state.toLowerCase() === 'x').length;
const total = items.length;
const current = items.find(([, state]) => state.toLowerCase() !== 'x');
const phaseMatches = [...roadmap.matchAll(/^## (Phase \d+:[^\n]+)/gm)];
const phaseLines = phaseMatches.map((match) => match[1]);
const completedPhases = phaseMatches.filter((match, index) => {
  const sectionStart = match.index + match[0].length;
  const sectionEnd = phaseMatches[index + 1]?.index ?? roadmap.length;
  const section = roadmap.slice(sectionStart, sectionEnd);
  return !/^- \[ \]/m.test(section);
}).length;
const phaseNumbers = phaseLines.map((phase) => Number(phase.match(/^Phase (\d+)/)?.[1] ?? 0));
const lastPhase = Math.max(...phaseNumbers, 0);

console.log(`StreamForge roadmap: ${completed}/${total} checkpoints complete (${Math.round((completed / total) * 100)}%)`);
console.log(`Phases complete: ${completedPhases}/${phaseLines.length}`);
console.log(`Implementation status: ${current ? `next — ${current[2].trim()}` : `complete through Phase ${lastPhase}`}`);
console.log('UI overhaul: shipped in main / v1.0.0');

if (process.argv.includes('--verify')) {
  console.log('\nVerification commands:');
  const checks = [
    ['frontend typecheck', 'npm run typecheck', 'frontend'],
    ['frontend build', 'npm run build', 'frontend'],
  ];
  for (const [label, command, cwd] of checks) {
    console.log(`- ${label}: running`);
    const result = spawnSync(command, { cwd: resolve(root, cwd), shell: true, stdio: 'inherit' });
    if (result.status !== 0) process.exit(result.status ?? 1);
  }
  console.log('- roadmap checkpoint: passed');
}
