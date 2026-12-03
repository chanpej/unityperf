import { expect, it } from 'vitest';
import { parseLogcat, filterLogs } from './adbLogs';
it('keeps multiline exceptions and filters by exact PID, level and source', () => {
  const rows = parseLogcat('--------- beginning of main\n12-02 10:00:00.001  123  120 E AndroidRuntime: FATAL EXCEPTION\n  at Main.java\n12-02 10:00:01.000 1234 120 W Unity : OnLowMemory\n');
  expect(rows).toHaveLength(2);
  expect(filterLogs(rows,'main.java','123','android','W','crash')).toEqual([rows[0]]);
  expect(filterLogs(rows,'','123','','','memory')).toEqual([]);
  expect(filterLogs(rows,'','','','','memory')).toEqual([rows[1]]);
});
