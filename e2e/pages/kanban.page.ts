import { type Page, type Locator, expect } from '@playwright/test';
import { BasePage } from './base.page';

export class KanbanPage extends BasePage {
  readonly board: Locator;
  readonly columns: Locator;
  readonly cards: Locator;
  readonly createButton: Locator;
  readonly filterBar: Locator;

  constructor(page: Page) {
    super(page);
    this.board = page.locator('.kanban-board');
    this.columns = page.locator('.rl-board-column');
    this.cards = page.locator('.kanban-card');
    this.createButton = page.locator('button:has-text("+ New"), button:has-text("New")');
    this.filterBar = page.locator('.filter-bar');
  }

  /** The count shown on a card for a count field, found by its spoken label. */
  cardMetaCount(cardTitle: string, label: string): Locator {
    return this.cards.filter({ hasText: cardTitle }).locator('.rl-meta-item').filter({ hasText: label });
  }

  /** The busy indicator on a card (TKT-21G6JS). */
  cardBusy(cardTitle: string): Locator {
    return this.cards.filter({ hasText: cardTitle }).locator('.rl-busy');
  }

  /**
   * The card shows the busy indicator. `text` matches what a sighted user
   * sees; `name` is what a screen reader hears, from the hidden text.
   */
  async expectCardBusy(cardTitle: string, text: RegExp, name: RegExp) {
    const busy = this.cardBusy(cardTitle);
    await expect(busy.locator('.rl-busy__text')).toHaveText(text);
    await expect(busy.locator('.rl-visually-hidden')).toHaveText(name);
  }

  async expectNoCardBusy(cardTitle: string) {
    await expect(this.cards.filter({ hasText: cardTitle })).toBeVisible();
    await expect(this.cardBusy(cardTitle)).toHaveCount(0);
  }

  async expectCardMetaCount(cardTitle: string, label: string, count: number) {
    await expect(this.cardMetaCount(cardTitle, label)).toHaveText(new RegExp(`^${count}\\s`));
  }

  async expectNoCardMetaCount(cardTitle: string, label: string) {
    await expect(this.cards.filter({ hasText: cardTitle })).toBeVisible();
    await expect(this.cardMetaCount(cardTitle, label)).toHaveCount(0);
  }

  async navigateToKanban(kanbanId: string) {
    await this.navigateTo(`/kanban/${kanbanId}`);
    await this.waitForSpinnerToDisappear();
  }

  async getColumnCount(): Promise<number> {
    return this.columns.count();
  }

  async getCardCount(): Promise<number> {
    return this.cards.count();
  }

  async getColumnCardCount(columnName: string): Promise<number> {
    const column = this.columns.filter({ hasText: columnName });
    return column.locator('.kanban-card').count();
  }

  getColumn(name: string): Locator {
    return this.columns.filter({ has: this.page.locator('.rl-section-heading').filter({ hasText: name }) });
  }

  /** The detail panel a plain card click opens over the board. */
  get detailPanel(): Locator {
    return this.page.locator('.entity-detail-panel');
  }

  /** The open panel's title heading. */
  get detailPanelHeading(): Locator {
    return this.detailPanel.getByRole('heading').first();
  }

  /** Open a card in the detail panel with a plain click. */
  async clickCard(cardTitle: string) {
    await this.cards.filter({ hasText: cardTitle }).click();
    await expect(this.detailPanel).toBeVisible();
  }

  /** Go to a card's own page: open the panel, then expand it. */
  async openCardPage(cardTitle: string) {
    await this.clickCard(cardTitle);
    await this.detailPanel.getByRole('button', { name: 'Expand' }).click();
    await this.page.waitForURL(/\/entity\/|\/form\//);
  }

  /** Modifier-click a kanban card and return the tab it opens (TKT-3CSZRG). */
  async openCardInNewTab(cardId: string, modifier: 'ControlOrMeta' = 'ControlOrMeta') {
    const popupPromise = this.page.context().waitForEvent('page');
    await this.cards.filter({ hasText: cardId }).click({ modifiers: [modifier] });
    return popupPromise;
  }

  /** Drag a card onto a column with the real pointer and wait for the
   *  resulting PATCH response. */
  private async dragCardToColumnLocator(card: Locator, column: Locator) {
    const patchPromise = this.page.waitForResponse(
      r => /\/api\/v1\/[^/]+\/[^/]+$/.test(r.url()) && r.request().method() === 'PATCH',
      { timeout: 5000 },
    ).catch(() => null);
    // Stepped moves rather than dragTo: the browser needs a few pointer moves
    // to start a native drag, and one jump to the target can race it.
    const from = (await card.boundingBox())!;
    const to = (await column.boundingBox())!;
    const start = { x: from.x + from.width / 2, y: from.y + from.height / 2 };
    const end = { x: to.x + to.width / 2, y: to.y + Math.min(to.height / 2, 120) };
    await this.page.mouse.move(start.x, start.y);
    await this.page.mouse.down();
    await this.page.mouse.move(start.x + 5, start.y + 5, { steps: 2 });
    await this.page.mouse.move(end.x, end.y, { steps: 10 });
    await this.page.mouse.up();
    await patchPromise;
  }

  async dragCardToColumn(cardTitle: string, targetColumnName: string) {
    const card = this.cards.filter({ hasText: cardTitle });
    const targetColumn = this.getColumn(targetColumnName);
    await this.dragCardToColumnLocator(card, targetColumn);
  }

  async dragCardByIdToColumn(cardId: string, targetColumnName: string) {
    const card = this.cards.filter({ hasText: cardId });
    const targetColumn = this.getColumn(targetColumnName);
    await this.dragCardToColumnLocator(card, targetColumn);
  }

  /** Move a card with the board's keyboard path: pick it up, arrow to the
   *  target column, drop. Waits for the resulting PATCH response. */
  async moveCardByKeyboard(cardTitle: string, targetColumnName: string) {
    const card = this.cards.filter({ hasText: cardTitle });
    await expect(card).toBeVisible();
    await expect(this.getColumn(targetColumnName)).toHaveCount(1);
    const titles = await this.columns.locator('.rl-section-heading').allInnerTexts();
    const from = await this.columns.evaluateAll(
      (cols, el) => cols.findIndex((c) => c.contains(el)),
      await card.elementHandle(),
    );
    const to = titles.findIndex((t) => t.includes(targetColumnName));
    if (from === -1 || to === -1) throw new Error(`card or column not found: from=${from} to=${to}`);
    const patchPromise = this.page.waitForResponse(
      r => /\/api\/v1\/[^/]+\/[^/]+$/.test(r.url()) && r.request().method() === 'PATCH',
    );
    await card.locator('xpath=..').focus();
    await this.page.keyboard.press('Enter');
    const key = to > from ? 'ArrowRight' : 'ArrowLeft';
    for (let i = 0; i < Math.abs(to - from); i++) await this.page.keyboard.press(key);
    await this.page.keyboard.press('Enter');
    await patchPromise;
  }

  /** Pick a value in the filter control labelled `label`. The board renders
   *  the list's FilterBar, so it is found the way the list page finds it. */
  async setFilter(label: string, value: string) {
    await this.openFilterMenu();
    const control = this.filterPanel.locator('.filter-item').filter({ hasText: new RegExp(label, 'i') });
    await this.pickFilterOption(control, value);
    await this.waitForSpinnerToDisappear();
  }

  /** Sort the board and wait for the read that carries the sort. */
  async sortByAndWaitForRead(property: string, direction: 'Ascending' | 'Descending', sortParam: string) {
    const read = this.page.waitForRequest(
      (r) => r.url().includes('/api/v1/') && r.url().includes(`sort=${encodeURIComponent(sortParam)}`),
    );
    await this.sortBy(property, direction);
    await read;
  }

  /** The create dialog New opens over the board. */
  get createDialog(): Locator {
    return this.page.getByRole('dialog');
  }

  /** Opens the create dialog from the first column's Add. */
  async clickCreate() {
    await this.columnAddButtons.first().click();
    await expect(this.createDialog).toBeVisible();
  }

  /** The per-column "+" buttons of a board whose columns offer create. */
  get columnAddButtons(): Locator {
    return this.page.locator('.rl-board-column__add');
  }

  /** The board's columns offer Add, so the header carries no New button. */
  async expectColumnAddWithoutHeaderNew() {
    await expect(this.columnAddButtons.first()).toBeVisible();
    await expect(this.page.getByRole('button', { name: 'New', exact: true })).toHaveCount(0);
  }

  /** Press the dialog's Create, not "Create & add another". */
  async submitCreateDialog() {
    await this.createDialog.getByRole('button', { name: /^Create(?! &)/ }).click();
  }

  async expectColumnCount(count: number) {
    await expect(this.columns).toHaveCount(count);
  }

  async expectColumnLabel(label: string) {
    await expect(this.page.locator('.rl-section-heading').filter({ hasText: label })).toBeVisible();
  }

  async expectFirstCardSeverityVisible() {
    await expect(this.cards.first().getByText(/high|critical|medium|low/)).toBeVisible();
  }

  async expectCardCount(count: number) {
    await expect(this.cards).toHaveCount(count);
  }

  async expectCardInColumn(cardTitle: string, columnName: string) {
    const column = this.getColumn(columnName);
    await expect(column.locator('.kanban-card').filter({ hasText: cardTitle })).toBeVisible();
  }

  async expectCardIdInColumn(cardId: string, columnName: string) {
    const column = this.getColumn(columnName);
    await expect(column.locator('.kanban-card').filter({ hasText: cardId })).toBeVisible();
  }

  async expectColumnCardCount(columnName: string, count: number) {
    const column = this.getColumn(columnName);
    const countBadge = column.locator('.rl-count');
    await expect(countBadge).toHaveText(String(count));
  }

  async expectColumnCountVisible(columnName: string) {
    const column = this.getColumn(columnName);
    await expect(column.locator('.rl-count')).toBeVisible();
  }

  /** Fold a column away with the collapse button on its heading. */
  async collapseColumn(name: string) {
    await this.page.getByRole('button', { name: `Collapse ${name}`, exact: true }).click();
  }

  /** Open a collapsed column by clicking its rail. */
  async expandColumn(name: string) {
    await this.collapsedRail(name).click();
  }

  /**
   * A collapsed column's rail, which is its expand button. Its label follows
   * the interface language, so a spec that pins a Dutch browser locale gets
   * the Dutch label (TKT-ZL1QAO).
   */
  collapsedRail(name: string): Locator {
    const escaped = name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
    return this.page.getByRole('button', { name: new RegExp(`^(Expand ${escaped}|${escaped} uitklappen)$`) });
  }

  /** Drag a card onto a collapsed column's rail with the real pointer. */
  async dragCardToCollapsedColumn(cardTitle: string, columnName: string) {
    await this.dragCardToColumnLocator(this.cards.filter({ hasText: cardTitle }), this.collapsedRail(columnName));
  }

  async expectColumnCollapsed(name: string, count: number) {
    await expect(this.collapsedRail(name)).toBeVisible();
    await expect(this.collapsedRail(name).locator('.rl-count')).toHaveText(String(count));
  }

  async expectColumnExpanded(name: string) {
    await expect(this.collapsedRail(name)).toHaveCount(0);
    await expect(this.page.getByRole('button', { name: `Collapse ${name}`, exact: true })).toBeVisible();
  }

  /** The lines under a column heading, from its `column_summary`. */
  async expectColumnSummary(columnName: string, lines: RegExp[]) {
    await expect(this.getColumn(columnName).locator('.rl-board-column__summary p')).toHaveText(lines);
  }

  /** The same lines, joined, on a collapsed column's rail. */
  async expectCollapsedColumnSummary(columnName: string, text: RegExp) {
    await expect(this.collapsedRail(columnName).locator('.rl-board-column-collapsed__summary')).toHaveText(text);
  }

  /** The colour of a column heading's status dot (StatusColor name). */
  async expectColumnColor(columnName: string, color: string) {
    await expect(this.getColumn(columnName).locator('.rl-section-heading .rl-status-dot')).toHaveClass(
      new RegExp(`rl-status-dot--${color}\\b`),
    );
  }

  /** The text of a card's field lines. */
  async expectCardFieldText(cardTitle: string, text: RegExp) {
    await expect(this.cards.filter({ hasText: cardTitle }).locator('.card-field')).toHaveText(text);
  }

  /** A url-widget card field; `href` null means plain text. */
  async expectCardUrl(cardTitle: string, text: string, href: string | null) {
    await this.expectUrlValue(this.cards.filter({ hasText: cardTitle }).locator('.card-field'), text, href);
  }

  /** Clicks the url-widget link on a card and returns the URL of the tab it
   *  opened. The card itself must not open: the page URL stays the same. */
  async clickCardUrl(cardTitle: string, text: string): Promise<string> {
    const before = this.page.url();
    const link = this.cards.filter({ hasText: cardTitle }).locator('.card-field a', { hasText: text });
    const [popup] = await Promise.all([this.page.context().waitForEvent('page'), link.click()]);
    const url = popup.url();
    await popup.close();
    await expect(this.page).toHaveURL(before);
    return url;
  }

  /** The enum badges on a card's field lines, in order, with their colours
   * (the badge--<colour> class of each). */
  async expectCardBadges(cardTitle: string, badges: Array<{ text: string; color: string }>) {
    const found = this.cards.filter({ hasText: cardTitle }).locator('.card-field .badge');
    await expect(found).toHaveText(badges.map((b) => b.text));
    for (const [i, b] of badges.entries()) {
      await expect(found.nth(i)).toHaveClass(new RegExp(`\\bbadge--${b.color}\\b`));
    }
  }

  /** A card shows no field lines at all. */
  async expectNoCardFields(cardTitle: string) {
    await expect(this.cards.filter({ hasText: cardTitle })).toBeVisible();
    await expect(this.cards.filter({ hasText: cardTitle }).locator('.card-field')).toHaveCount(0);
  }

  async expectEmptyColumn(columnName: string) {
    const column = this.getColumn(columnName);
    await expect(column.locator('.empty-column')).toBeVisible();
  }

  /** The toned cells of a swimlane board, in lane then column order (TKT-83S9G0Z). */
  get tonedCells(): Locator {
    return this.page.locator('.rl-swimlane-column--toned');
  }

  /**
   * A toned cell shows its label as text and is painted with a theme token,
   * never a literal colour. The painted background is not transparent.
   */
  async expectTonedCell(index: number, label: string, token: string) {
    const cell = this.tonedCells.nth(index);
    await expect(cell.locator('.rl-swimlane-column__tone')).toHaveText(label);
    await expect(cell).toHaveAttribute('style', new RegExp(`--rl-swimlane-cell-bg: var\\(${token}\\)`));
    const bg = await cell.evaluate((el) => getComputedStyle(el).backgroundColor);
    expect(bg).not.toBe('rgba(0, 0, 0, 0)');
  }

  async expectTonedCellCount(count: number) {
    await expect(this.tonedCells).toHaveCount(count);
  }

  async expectCardInTonedCell(index: number, cardTitle: string) {
    await expect(this.tonedCells.nth(index).locator('.kanban-card').filter({ hasText: cardTitle })).toBeVisible();
  }

  /**
   * The quick-add input of a column, or of a swimlane cell (TKT-IP4273S).
   * Its accessible name is "Add a card to <column>", with ", <lane>" in a
   * swimlane cell.
   */
  quickAddInput(column: string, lane?: string): Locator {
    const name = lane ? `Add a card to ${column}, ${lane}` : `Add a card to ${column}`;
    return this.page.getByRole('textbox', { name, exact: true });
  }

  get quickAddInputs(): Locator {
    return this.page.locator('[data-testid="kanban-quick-add"] input');
  }

  /** Type a title into a quick-add input and press Enter. */
  async quickAdd(title: string, column: string, lane?: string) {
    const input = this.quickAddInput(column, lane);
    await input.fill(title);
    await input.press('Enter');
  }

  /** The swimlane cell that holds the quick-add input for column and lane. */
  swimlaneCell(column: string, lane: string): Locator {
    return this.page.locator('.rl-swimlane-column', { has: this.quickAddInput(column, lane) });
  }

  async expectCardInCell(cardTitle: string, column: string, lane: string) {
    await expect(this.swimlaneCell(column, lane).locator('.kanban-card').filter({ hasText: cardTitle })).toBeVisible();
  }

  /** The "Add column" control at the end of the board (TKT-1X5G3BP). */
  get addColumnControl(): Locator {
    return this.page.locator('[data-testid="kanban-add-column"]');
  }

  get addColumnButton(): Locator {
    return this.addColumnControl.getByRole('button', { name: 'Add column', exact: true });
  }

  /** Open the control, type a name and press Enter. A save reloads the page. */
  async addColumn(name: string) {
    await this.addColumnButton.click();
    const input = this.addColumnControl.getByRole('textbox', { name: 'Name of the new column', exact: true });
    await input.fill(name);
    await input.press('Enter');
  }

  async expectAddColumnError(text: string) {
    await expect(this.addColumnControl).toContainText(text);
  }

  /** The input cleared after a create, ready for the next card. */
  async expectQuickAddReady(column: string, lane?: string) {
    const input = this.quickAddInput(column, lane);
    await expect(input).toHaveValue('');
    await expect(input).toBeFocused();
  }
}
