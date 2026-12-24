import assert from 'node:assert/strict';
import { test } from 'node:test';
import { storyText } from './storytext.ts';

test('a story reads as headed scenes, with names on what people say', () => {
  const line = (role: string, speakerName: string, content: string) => ({ role, speakerName, content });
  assert.equal(
    storyText('Salt\nmarsh', [
      {
        name: 'The Gilded Eel', when: 'Day 1 · 19:00',
        lines: [
          line('narrator', '', '*Rain.*\r\n\r\n*More rain.*'),
          line('player', 'Aria', '"Evening."'),
          line('system', '', '[🎲 Aria: sneak (normal) 2d6 = 9, success at a cost]'),
          line('system', '', 'They travel north.'),
          line('character', 'Odo', '  '),
        ],
      },
      { name: 'Empty', when: '', lines: [] },
      { name: 'Scene 3', when: '', lines: [line('character', 'Odo', 'Shut.')] },
    ]),
    [
      '# Salt marsh', '## The Gilded Eel', '*Day 1 · 19:00*', '*Rain.*\n\n*More rain.*', '**Aria:** "Evening."',
      '> 🎲 Aria: sneak (normal) 2d6 = 9, success at a cost', '*They travel north.*', '## Scene 3', '**Odo:** Shut.\n',
    ].join('\n\n'),
  );
});
