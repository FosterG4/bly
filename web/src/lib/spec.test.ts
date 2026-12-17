import { describe, expect, it } from 'vitest';
import {
  cronFromForm,
  describeCron,
  emptyTemplateForm,
  formFromTemplate,
  specFromForm,
  templateFormSchema,
} from './spec';

describe('schedule builder', () => {
  it('builds cron expressions', () => {
    expect(cronFromForm({ ...emptyTemplateForm, schedule: 'daily', minute: '30', hour: '2' })).toBe('30 2 * * *');
    expect(cronFromForm({ ...emptyTemplateForm, schedule: 'weekly', weekday: '3', hour: '4' })).toBe('0 4 * * 3');
    expect(cronFromForm({ ...emptyTemplateForm, schedule: 'monthly', day: '15' })).toBe('0 0 15 * *');
    expect(cronFromForm({ ...emptyTemplateForm, schedule: 'hourly', minute: '15' })).toBe('15 * * * *');
    expect(cronFromForm({ ...emptyTemplateForm, schedule: 'custom', cron: '5  4 * * 1' })).toBe('5 4 * * 1');
  });
  it('builds specs matching the adapter expectation', () => {
    const spec = specFromForm({ ...emptyTemplateForm, name: 'T', schedule: 'daily', minute: '30', hour: '2', exclude_paths: '/tmp, /var/tmp/' });
    expect(spec).toMatchObject({
      job_name: 'T',
      backup_method: 'compressed',
      backup_type: 'full',
      schedule: 'daily',
      minute: '30',
      hour: '2',
      exclude_paths: ['/tmp', '/var/tmp/'],
    });
    const custom = specFromForm({ ...emptyTemplateForm, name: 'C', schedule: 'custom', cron: '0 3 * * 1' });
    expect(custom.cron).toBe('0 3 * * 1');
    expect(custom.schedule).toBe('custom');
  });
  it('round-trips a template', () => {
    const spec = specFromForm({ ...emptyTemplateForm, name: 'T', schedule: 'weekly', weekday: '2', hour: '5', minute: '10' });
    const form = formFromTemplate({ name: 'T', description: '', client_id: '', spec });
    expect(form.schedule).toBe('weekly');
    expect(form.weekday).toBe('2');
    expect(form.hour).toBe('5');
    expect(form.minute).toBe('10');
  });
  it('describes common crons', () => {
    expect(describeCron('0 * * * *')).toBe('Every hour at minute 00');
    expect(describeCron('30 2 * * *')).toBe('Daily at 02:30');
    expect(describeCron('0 4 * * 3')).toBe('Every Wednesday at 04:00');
    expect(describeCron('0 0 15 * *')).toBe('Monthly on day 15 at 00:00');
    expect(describeCron('bad')).toContain('Invalid cron');
  });
  it('validates the form schema', () => {
    expect(templateFormSchema.safeParse({ ...emptyTemplateForm, name: '' }).success).toBe(false);
    expect(templateFormSchema.safeParse({ ...emptyTemplateForm, name: 'ok', backup_method: 'nope' }).success).toBe(false);
    expect(templateFormSchema.safeParse({ ...emptyTemplateForm, name: 'ok' }).success).toBe(true);
  });
});
