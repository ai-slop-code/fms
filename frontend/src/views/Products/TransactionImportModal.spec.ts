import { mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { ProductRow } from '@/db/db'
import type { ImportPreview, ImportRow, ImportRun } from '@/api/imports'

const {
  commitTransactionImport,
  discardTransactionImport,
  getTransactionImport,
  listTransactionImports,
  patchTransactionImportRow,
  previewTransactionImport,
  resetTransactionImportRow,
  runOnce,
  toastSuccess,
  toastInfo,
} = vi.hoisted(() => ({
  commitTransactionImport: vi.fn(),
  discardTransactionImport: vi.fn(),
  getTransactionImport: vi.fn(),
  listTransactionImports: vi.fn(),
  patchTransactionImportRow: vi.fn(),
  previewTransactionImport: vi.fn(),
  resetTransactionImportRow: vi.fn(),
  runOnce: vi.fn(),
  toastSuccess: vi.fn(),
  toastInfo: vi.fn(),
}))

vi.mock('@/api/imports', () => ({
  commitTransactionImport,
  discardTransactionImport,
  getTransactionImport,
  listTransactionImports,
  patchTransactionImportRow,
  previewTransactionImport,
  resetTransactionImportRow,
}))

vi.mock('@/sync/engine', () => ({ runOnce }))

vi.mock('@/composables/useToast', () => ({
  useToast: () => ({
    success: toastSuccess,
    info: toastInfo,
    error: vi.fn(),
    dismiss: vi.fn(),
  }),
}))

import TransactionImportModal from './TransactionImportModal.vue'

const product: ProductRow = {
  uuid: 'product-1',
  kind: 'current',
  name: 'Main',
  bank_code: 'revolut',
  currency: 'EUR',
  opening_balance_cents: 0,
  iban: null,
  credit_limit_cents: null,
  statement_day: null,
  due_day: null,
  deleted: 0,
  updated_at: '2026-01-01T00:00:00Z',
}

const stubs = {
  Teleport: true,
  UiModal: {
    props: ['open', 'title', 'wide'],
    emits: ['update:open'],
    template:
      '<div v-if="open" class="ui-modal-stub"><h2>{{ title }}</h2><slot /><footer><slot name="footer" /></footer></div>',
  },
  UiCard: {
    props: ['title'],
    template: '<section><h3>{{ title }}</h3><slot /></section>',
  },
  UiButton: {
    props: ['disabled', 'loading', 'variant'],
    emits: ['click'],
    template:
      '<button :disabled="disabled || loading" @click="$emit(\'click\', $event)"><slot /></button>',
  },
  UiInput: {
    props: ['modelValue', 'label', 'type'],
    emits: ['update:modelValue'],
    template:
      '<label><span>{{ label }}</span><input :type="type" :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" /></label>',
  },
  UiSelect: {
    props: ['modelValue', 'label', 'options'],
    emits: ['update:modelValue'],
    template:
      '<label><span>{{ label }}</span><select :value="modelValue" @change="$emit(\'update:modelValue\', $event.target.value)"><option v-for="opt in options" :key="opt.value" :value="opt.value">{{ opt.label }}</option></select></label>',
  },
  UiTable: {
    props: ['columns'],
    template: '<table><tbody><slot /></tbody></table>',
  },
  UiBadge: {
    props: ['variant'],
    template: '<span><slot /></span>',
  },
  UiMoney: {
    props: ['amountCents', 'currency'],
    template: '<span>{{ amountCents }} {{ currency }}</span>',
  },
}

function makeRow(overrides: Partial<ImportRow> = {}): ImportRow {
  return {
    row_index: 1,
    booked_at: '2026-01-01T00:00:00Z',
    direction: 'out',
    amount_cents: 860,
    currency: 'EUR',
    status: 'posted',
    counterparty: 'Bolt',
    description: 'Bolt',
    fee_cents: 0,
    dedup_strength: 'strong',
    decision: 'import',
    parse_warnings: [],
    ...overrides,
  }
}

function makeRun(overrides: Partial<ImportRun> = {}): ImportRun {
  return {
    uuid: 'run-1',
    product_uuid: 'product-1',
    file_name: 'revolut_current_account.csv',
    file_sha256: 'sha',
    detector_status: 'matched',
    confidence: 'high',
    status: 'preview',
    total_rows: 1,
    resolved_rows: 1,
    pending_rows: 0,
    import_rows: 1,
    duplicate_rows: 0,
    rejected_rows: 0,
    warning_count: 0,
    warnings: [],
    file_purge_at: '2026-01-08T00:00:00Z',
    history_purge_at: '2026-06-30T00:00:00Z',
    uploaded_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
    ...overrides,
  }
}

function makePreview(overrides: Partial<ImportPreview> = {}): ImportPreview {
  const previewRows = overrides.rows ?? [makeRow()]
  const run = overrides.run ?? makeRun()
  return {
    run,
    detector: overrides.detector ?? {
      status: 'matched',
      format_key: 'revolut.current.csv.v1',
      bank_code: 'revolut',
      product_kind: 'current',
      confidence: 'high',
      reasons: ['recognized-revolut-header-set'],
    },
    summary: overrides.summary ?? {
      total_rows: run.total_rows,
      import_rows: run.import_rows,
      duplicate_rows: run.duplicate_rows,
      rejected_rows: run.rejected_rows,
      warning_count: run.warning_count,
    },
    rows: previewRows,
  }
}

function findButton(wrapper: ReturnType<typeof mount>, label: string) {
  const button = wrapper.findAll('button').find((item) => item.text() === label)
  if (!button) {
    throw new Error(`button not found: ${label}`)
  }
  return button
}

async function flush(): Promise<void> {
  await Promise.resolve()
  await Promise.resolve()
}

async function openModal(wrapper: ReturnType<typeof mount>): Promise<void> {
  await wrapper.setProps({ open: true })
  await flush()
}

describe('TransactionImportModal', () => {
  beforeEach(() => {
    commitTransactionImport.mockReset()
    discardTransactionImport.mockReset()
    getTransactionImport.mockReset()
    listTransactionImports.mockReset()
    patchTransactionImportRow.mockReset()
    previewTransactionImport.mockReset()
    resetTransactionImportRow.mockReset()
    runOnce.mockReset()
    toastSuccess.mockReset()
    toastInfo.mockReset()
    listTransactionImports.mockResolvedValue([])
  })

  it('renders preview warnings and blocks commit when confidence is not high', async () => {
    previewTransactionImport.mockResolvedValue(
      makePreview({
        run: makeRun({
          confidence: 'low',
          warning_count: 1,
          warnings: ['detected bank does not match the selected product'],
        }),
        detector: {
          status: 'matched',
          format_key: 'revolut.current.csv.v1',
          bank_code: 'revolut',
          product_kind: 'current',
          confidence: 'low',
          reasons: ['bank-mismatch'],
        },
      }),
    )

    const wrapper = mount(TransactionImportModal, {
      props: { product, open: false },
      global: { stubs },
    })
    await openModal(wrapper)

    expect(listTransactionImports).toHaveBeenCalledWith('product-1')

    const input = wrapper.get('input[type="file"]')
    Object.defineProperty(input.element, 'files', {
      value: [new File(['preview'], 'statement.csv', { type: 'text/csv' })],
    })
    await input.trigger('change')
    await findButton(wrapper, 'Preview import').trigger('click')
    await flush()

    expect(wrapper.text()).toContain('detected bank does not match the selected product')
    expect(findButton(wrapper, 'Commit import').attributes('disabled')).toBeDefined()
    expect(commitTransactionImport).not.toHaveBeenCalled()
  })

  it('handles import rows without parse warnings', async () => {
    previewTransactionImport.mockResolvedValue(
      makePreview({ rows: [makeRow({ parse_warnings: null })] }),
    )

    const wrapper = mount(TransactionImportModal, {
      props: { product, open: false },
      global: { stubs },
    })
    await openModal(wrapper)

    const input = wrapper.get('input[type="file"]')
    Object.defineProperty(input.element, 'files', {
      value: [new File(['preview'], 'statement.csv', { type: 'text/csv' })],
    })
    await input.trigger('change')
    await findButton(wrapper, 'Preview import').trigger('click')
    await flush()

    expect(wrapper.text()).toContain('ready')
    expect(wrapper.text()).toContain('—')
  })

  it('commits a high-confidence preview and closes the modal', async () => {
    previewTransactionImport.mockResolvedValue(makePreview())
    commitTransactionImport.mockResolvedValue({ run: makeRun({ status: 'committed' }) })
    getTransactionImport.mockResolvedValue({
      run: makeRun({ status: 'committed' }),
      rows: [makeRow({ transaction_uuid: 'tx-1' })],
      page: 1,
      page_size: 100000,
    })
    listTransactionImports.mockResolvedValueOnce([]).mockResolvedValueOnce([makeRun()])

    const wrapper = mount(TransactionImportModal, {
      props: { product, open: false },
      global: { stubs },
    })
    await openModal(wrapper)

    const input = wrapper.get('input[type="file"]')
    Object.defineProperty(input.element, 'files', {
      value: [new File(['preview'], 'statement.csv', { type: 'text/csv' })],
    })
    await input.trigger('change')
    await findButton(wrapper, 'Preview import').trigger('click')
    await flush()
    await findButton(wrapper, 'Commit import').trigger('click')
    await flush()

    expect(commitTransactionImport).toHaveBeenCalledWith('run-1')
    expect(runOnce).toHaveBeenCalledOnce()
    expect(toastSuccess).toHaveBeenCalledWith('Transactions imported.')
    expect(wrapper.emitted('update:open')).toEqual([[false]])
  })

  it('defaults to needs-review rows and saves staged row edits', async () => {
    previewTransactionImport.mockResolvedValue(
      makePreview({
        run: makeRun({
          total_rows: 2,
          resolved_rows: 1,
          pending_rows: 1,
          import_rows: 1,
          rejected_rows: 1,
        }),
        rows: [
          makeRow({ row_index: 1, decision: 'reject', decision_reason: 'amount missing' }),
          makeRow({ row_index: 2 }),
        ],
      }),
    )
    patchTransactionImportRow.mockResolvedValue({
      run: makeRun({
        total_rows: 2,
        resolved_rows: 2,
        pending_rows: 0,
        import_rows: 2,
        rejected_rows: 0,
      }),
      rows: [
        makeRow({
          row_index: 1,
          edited_at: '2026-01-01T00:00:00Z',
          edited_fields: { amount_cents: 860 },
        }),
        makeRow({ row_index: 2 }),
      ],
      page: 1,
      page_size: 100000,
    })

    const wrapper = mount(TransactionImportModal, {
      props: { product, open: false },
      global: { stubs },
    })
    await openModal(wrapper)

    const input = wrapper.get('input[type="file"]')
    Object.defineProperty(input.element, 'files', {
      value: [new File(['preview'], 'statement.csv', { type: 'text/csv' })],
    })
    await input.trigger('change')
    await findButton(wrapper, 'Preview import').trigger('click')
    await flush()

    expect(wrapper.text()).toContain('amount missing')
    expect(wrapper.text()).not.toContain('row_index: 2')

    await findButton(wrapper, 'Edit').trigger('click')
    const amountInput = wrapper
      .findAll('input')
      .find((item) => item.attributes('type') === 'number')
    await amountInput?.setValue('8.60')
    await findButton(wrapper, 'Save row').trigger('click')
    await flush()

    expect(patchTransactionImportRow).toHaveBeenCalledWith(
      'run-1',
      1,
      expect.objectContaining({ amount_cents: 860 }),
    )
    expect(wrapper.text()).toContain('edited')
  })

  it('reopens partial runs from history and resets edited rows', async () => {
    listTransactionImports.mockResolvedValue([
      makeRun({
        uuid: 'run-2',
        status: 'partial',
        pending_rows: 1,
        resolved_rows: 0,
        import_rows: 0,
        rejected_rows: 1,
      }),
    ])
    getTransactionImport.mockResolvedValue({
      run: makeRun({
        uuid: 'run-2',
        status: 'partial',
        pending_rows: 1,
        resolved_rows: 0,
        import_rows: 0,
        rejected_rows: 1,
      }),
      rows: [makeRow({ row_index: 4, decision: 'reject', edited_at: '2026-01-01T00:00:00Z' })],
      page: 1,
      page_size: 100000,
    })
    resetTransactionImportRow.mockResolvedValue({
      run: makeRun({
        uuid: 'run-2',
        status: 'partial',
        pending_rows: 1,
        resolved_rows: 0,
        import_rows: 0,
        rejected_rows: 1,
      }),
      rows: [makeRow({ row_index: 4, decision: 'reject' })],
      page: 1,
      page_size: 100000,
    })

    const wrapper = mount(TransactionImportModal, {
      props: { product, open: false },
      global: { stubs },
    })
    await openModal(wrapper)
    await wrapper.get('.import-modal__history-row').trigger('click')
    await flush()

    expect(wrapper.text()).toContain('partial')
    expect(wrapper.text()).toContain('edited')
    await findButton(wrapper, 'Reset').trigger('click')
    await flush()

    expect(resetTransactionImportRow).toHaveBeenCalledWith('run-2', 4)
  })

  it('discards an existing preview and clears the staged rows', async () => {
    previewTransactionImport.mockResolvedValue(makePreview())
    discardTransactionImport.mockResolvedValue(undefined)
    getTransactionImport.mockResolvedValue({
      run: makeRun(),
      rows: [makeRow({ row_index: 2 })],
      page: 1,
      page_size: 250,
    })
    listTransactionImports.mockResolvedValue([])

    const wrapper = mount(TransactionImportModal, {
      props: { product, open: false },
      global: { stubs },
    })
    await openModal(wrapper)

    const input = wrapper.get('input[type="file"]')
    Object.defineProperty(input.element, 'files', {
      value: [new File(['preview'], 'statement.csv', { type: 'text/csv' })],
    })
    await input.trigger('change')
    await findButton(wrapper, 'Preview import').trigger('click')
    await flush()
    await findButton(wrapper, 'Discard preview').trigger('click')
    await flush()

    expect(discardTransactionImport).toHaveBeenCalledWith('run-1')
    expect(toastInfo).toHaveBeenCalledWith('Import preview discarded.')
    expect(wrapper.text()).not.toContain('Detected format')
  })
})
