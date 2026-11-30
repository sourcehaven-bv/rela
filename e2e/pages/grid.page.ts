import { type Page, type Locator, expect } from '@playwright/test';
import { BasePage } from './base.page';

/** A record grid: a row per owner or row value, a column per day. */
export class GridPage extends BasePage {
  readonly table: Locator;

  constructor(page: Page) {
    super(page);
    this.table = page.locator('.grid-view .grid-table');
  }

  async navigateToGrid(id: string) {
    await this.navigateTo(`/grid/${id}`);
    await expect(this.table).toHaveAttribute('aria-busy', 'false');
  }

  /** The input of row `r`, day `c` (0 is Monday). */
  cell(r: number, c: number): Locator {
    return this.table.locator(`input[data-r="${r}"][data-c="${c}"]`);
  }

  /** The total of row `r`. */
  rowTotal(r: number): Locator {
    return this.table.locator('tbody tr').nth(r).locator('td.total');
  }

  /** Types `value` into a cell and leaves it with Enter, which saves it. */
  async enter(r: number, c: number, value: string) {
    const cell = this.cell(r, c);
    await cell.click();
    await cell.fill(value);
    await cell.press('Enter');
    await this.expectSaved(r, c);
  }

  /** Pastes tab-separated `text` into the grid, starting at a cell. */
  async paste(r: number, c: number, text: string) {
    await this.cell(r, c).focus();
    await this.cell(r, c).evaluate((el, data) => {
      const dt = new DataTransfer();
      dt.setData('text/plain', data);
      el.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true }));
    }, text);
  }

  /** Waits until no cell of row `r`, day `c` is saving or failed. */
  async expectSaved(r: number, c: number) {
    const td = this.cell(r, c).locator('xpath=..');
    await expect(td).not.toHaveClass(/saving|error|conflict/);
  }

  async expectCell(r: number, c: number, value: string) {
    await expect(this.cell(r, c)).toHaveValue(value);
  }

  async reload() {
    await this.page.reload();
    await expect(this.table).toHaveAttribute('aria-busy', 'false');
  }
}
