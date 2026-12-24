'use client';

import { Trash2 } from 'lucide-react';
import { useState } from 'react';
import { checklistResultLabels } from '@/components/lot/labels';
import { Button } from '@/components/ui/button';
import { Field, Fieldset } from '@/components/ui/field';
import { Icon } from '@/components/ui/icon';
import { IconButton } from '@/components/ui/icon-button';
import { Input, Textarea } from '@/components/ui/input';
import { Select, SelectItem } from '@/components/ui/select';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { inspectionSourceLabels } from './labels';
import { StaffAction } from './staff-action';

type Source = Schema<'InspectionSource'>;
type Result = Schema<'ChecklistResult'>;

interface Row {
  key: number;
  section: string;
  item: string;
  result: Result;
  note: string;
}

const NONE = 'none';
const emptyRow = (key: number): Row => ({ key, section: '', item: '', result: 'pass', note: '' });

const blank = {
  source: 'independent' as Source,
  organisation: '',
  inspector: '',
  date: '',
  summary: '',
  grade: '',
  report: NONE,
};

/** Records an inspection of the vehicle, with the inspector's checklist item by item. */
export function InspectionForm({
  listingId,
  reports,
  today,
}: {
  listingId: string;
  /** Report files uploaded for this listing. */
  reports: readonly { id: string; name: string }[];
  /** The calendar date in the market time zone: an inspection cannot be later. */
  today: string;
}) {
  const [form, setForm] = useState(blank);
  const [rows, setRows] = useState<readonly Row[]>([emptyRow(0)]);
  const set = (changes: Partial<typeof blank>) => setForm({ ...form, ...changes });
  const setRow = (key: number, changes: Partial<Row>) =>
    setRows(rows.map((row) => (row.key === key ? { ...row, ...changes } : row)));
  const filled = rows.filter((row) => row.section.trim() || row.item.trim() || row.note.trim());

  return (
    <StaffAction
      label="Record an inspection"
      dialogSize="lg"
      title="Record an inspection"
      description="The most recent inspection is the one the lot page shows. The inspector’s own name is kept for staff and is not published."
      confirm="Record the inspection"
      done="Inspection recorded"
      onOpen={() => {
        setForm(blank);
        setRows([emptyRow(0)]);
      }}
      check={() => {
        const errors: Record<string, string> = {};
        if (!form.date) errors.inspected_on = 'Enter the day of the inspection.';
        else if (form.date > today) errors.inspected_on = 'The day cannot be in the future.';
        for (const row of filled) {
          if (!row.section.trim() || !row.item.trim()) {
            errors[`row-${row.key}`] = 'Enter both the section and the item, or remove the line.';
          }
        }
        return errors;
      }}
      send={(reason) =>
        unwrap(
          api.POST('/v1/admin/listings/{id}/inspections', {
            params: { path: { id: listingId } },
            body: {
              source: form.source,
              inspected_on: form.date,
              ...(form.organisation.trim() ? { inspector_org: form.organisation.trim() } : {}),
              ...(form.inspector.trim() ? { inspector_name: form.inspector.trim() } : {}),
              ...(form.summary.trim() ? { summary: form.summary.trim() } : {}),
              ...(form.grade.trim() ? { overall_grade: form.grade.trim() } : {}),
              ...(form.report === NONE ? {} : { report_asset_id: form.report }),
              checklist: filled.map((row) => ({
                section: row.section.trim(),
                item: row.item.trim(),
                result: row.result,
                note: row.note.trim() || null,
              })),
              reason,
            },
          }),
        )
      }
    >
      {(errors) => (
        <>
          <div className="grid gap-5 sm:grid-cols-2">
            <Field label="Kind of inspection" error={errors.source}>
              <Select
                value={form.source}
                onValueChange={(value) => set({ source: value as Source })}
              >
                {(Object.keys(inspectionSourceLabels) as Source[]).map((source) => (
                  <SelectItem key={source} value={source}>
                    {inspectionSourceLabels[source]}
                  </SelectItem>
                ))}
              </Select>
            </Field>
            <Field label="Day of the inspection" error={errors.inspected_on}>
              <Input
                type="date"
                max={today}
                value={form.date}
                onChange={(event) => set({ date: event.target.value })}
              />
            </Field>
            <Field label="Inspection company" optional error={errors.inspector_org}>
              <Input
                maxLength={160}
                value={form.organisation}
                onChange={(event) => set({ organisation: event.target.value })}
              />
            </Field>
            <Field label="Inspector" optional error={errors.inspector_name}>
              <Input
                maxLength={120}
                value={form.inspector}
                onChange={(event) => set({ inspector: event.target.value })}
              />
            </Field>
            <Field
              label="Overall grade"
              optional
              hint="As the inspector wrote it, on their own scale."
              error={errors.overall_grade}
            >
              <Input
                maxLength={40}
                value={form.grade}
                onChange={(event) => set({ grade: event.target.value })}
              />
            </Field>
            <Field
              label="Report file"
              optional
              hint={
                reports.length === 0 ? 'No report has been uploaded.' : 'Uploaded by the seller.'
              }
              error={errors.report_asset_id}
            >
              <Select
                value={form.report}
                disabled={reports.length === 0}
                onValueChange={(report) => set({ report })}
              >
                <SelectItem value={NONE}>None</SelectItem>
                {reports.map((report) => (
                  <SelectItem key={report.id} value={report.id}>
                    {report.name}
                  </SelectItem>
                ))}
              </Select>
            </Field>
          </div>
          <Field label="Summary" optional error={errors.summary}>
            <Textarea
              rows={3}
              maxLength={2000}
              value={form.summary}
              onChange={(event) => set({ summary: event.target.value })}
            />
          </Field>
          <Fieldset
            legend="Checklist"
            hint="Copy the inspector’s results. Lines left empty are not saved."
          >
            <ol className="flex flex-col border-t border-mineral">
              {rows.map((row, index) => (
                <li key={row.key} className="border-b border-mineral py-3">
                  <div className="flex items-end gap-3">
                    <div className="grid min-w-0 flex-1 gap-3 sm:grid-cols-2">
                      <Field label="Section" error={errors[`row-${row.key}`]}>
                        <Input
                          maxLength={80}
                          placeholder="Body"
                          value={row.section}
                          onChange={(event) => setRow(row.key, { section: event.target.value })}
                        />
                      </Field>
                      <Field label="Item">
                        <Input
                          maxLength={160}
                          placeholder="Paint depth, rear bumper"
                          value={row.item}
                          onChange={(event) => setRow(row.key, { item: event.target.value })}
                        />
                      </Field>
                      <Field label="Result">
                        <Select
                          value={row.result}
                          onValueChange={(value) => setRow(row.key, { result: value as Result })}
                        >
                          {(Object.keys(checklistResultLabels) as Result[]).map((result) => (
                            <SelectItem key={result} value={result}>
                              {checklistResultLabels[result]}
                            </SelectItem>
                          ))}
                        </Select>
                      </Field>
                      <Field label="Note" optional>
                        <Input
                          maxLength={500}
                          value={row.note}
                          onChange={(event) => setRow(row.key, { note: event.target.value })}
                        />
                      </Field>
                    </div>
                    <IconButton
                      label={`Remove line ${index + 1}`}
                      onClick={() => setRows(rows.filter(({ key }) => key !== row.key))}
                    >
                      <Icon icon={Trash2} />
                    </IconButton>
                  </div>
                </li>
              ))}
            </ol>
            <div className="mt-2">
              <Button
                variant="secondary"
                size="sm"
                onClick={() =>
                  setRows([...rows, emptyRow(Math.max(-1, ...rows.map(({ key }) => key)) + 1)])
                }
              >
                Add a line
              </Button>
            </div>
          </Fieldset>
        </>
      )}
    </StaffAction>
  );
}
