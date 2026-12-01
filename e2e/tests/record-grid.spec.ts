import { gridTest as test, expect } from './grid-fixtures';
import { GridPage } from '../pages';

/**
 * The record grid (TKT-GCDCD17) on examples/record-grid: a row per
 * assignment, a column per day of the current week. Every step reloads to
 * prove the value reached the server, not only the input.
 */
test.describe('Record grid', () => {
  test('enters, edits, clears and pastes hours', async ({ appPage }) => {
    const grid = new GridPage(appPage);
    await grid.navigateToGrid('assignment_week');

    await grid.enter(0, 0, '7,5');
    await expect(grid.rowTotal(0)).toHaveText('7.5');
    await grid.reload();
    await grid.expectCell(0, 0, '7.5');

    await grid.enter(0, 0, '6');
    await expect(grid.rowTotal(0)).toHaveText('6');
    await grid.reload();
    await grid.expectCell(0, 0, '6');

    await grid.enter(0, 0, '');
    await expect(grid.rowTotal(0)).toHaveText('');
    await grid.reload();
    await grid.expectCell(0, 0, '');

    await grid.paste(0, 1, '1\t2\n3\t4\n');
    await expect(grid.rowTotal(0)).toHaveText('3');
    await expect(grid.rowTotal(1)).toHaveText('7');
    await grid.reload();
    await grid.expectCell(0, 1, '1');
    await grid.expectCell(0, 2, '2');
    await grid.expectCell(1, 1, '3');
    await grid.expectCell(1, 2, '4');
    await expect(grid.rowTotal(1)).toHaveText('7');
  });
});
