import { useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Button, ErrorBanner, QueryBoundary } from '../../components/ui';
import { deleteAccessRules, levelLabel, listAccessRules, useInvalidateAccess } from './api';
import { RuleDialog, groupRules, useProjectOptions, type RuleRow } from './RuleDialog';

/** Settings > Access Rules: every grant in the company, for admins. */
export function AccessRulesSection() {
  const invalidate = useInvalidateAccess();
  const rules = useQuery({ queryKey: ['access-rules', 'all'], queryFn: () => listAccessRules() });
  const projects = useProjectOptions();
  const [dialog, setDialog] = useState<{ row?: RuleRow } | null>(null);
  const [error, setError] = useState<unknown>(null);

  const names = useMemo(() => new Map((projects.data ?? []).map((project) => [project.id, project.name])), [projects.data]);
  const rows = useMemo(
    () => groupRules(rules.data ?? []).sort((a, b) => (names.get(a.project) ?? a.project).localeCompare(names.get(b.project) ?? b.project)),
    [rules.data, names],
  );

  const remove = async (row: RuleRow) => {
    if (!window.confirm(`Remove ${levelLabel(row.level)} access to ${names.get(row.project) ?? row.project}?`)) return;
    try {
      await deleteAccessRules(row.rules.map((rule) => rule.id));
      await invalidate();
    } catch (caught) {
      setError(caught);
    }
  };

  return (
    <div className="settings-section">
      <ErrorBanner error={error} />
      <h3 className="settings-title settings-title--plain">ACCESS RULES</h3>
      <p className="cell-secondary">Projects without rules stay open to everyone in the workspace. Once a project has a rule, only the listed groups can use it. Rules apply to sub projects too.</p>
      <QueryBoundary loading={rules.isLoading} error={rules.error}>
        <table className="data-table access-table">
          <thead><tr><th>RESOURCE</th><th>PERMISSION</th><th>GROUPS</th><th /></tr></thead>
          <tbody>
            {rows.length === 0 ? <tr><td colSpan={4} className="cell-secondary">No access rules</td></tr> : null}
            {rows.map((row) => (
              <tr key={`${row.project}-${row.level}`}>
                <td>{names.get(row.project) ?? row.project}</td>
                <td>{levelLabel(row.level)}</td>
                <td><div className="tag-list">{row.rules.map((rule) => <span className="tag" key={rule.id}>{rule.group}</span>)}</div></td>
                <td className="row-actions">
                  <Button variant="icon" aria-label={`Edit rule ${names.get(row.project) ?? row.project}`} title="Edit" onClick={() => setDialog({ row })}><span className="al-ico-edit" /></Button>
                  <Button variant="icon" aria-label={`Remove rule ${names.get(row.project) ?? row.project}`} title="Remove" onClick={() => void remove(row)}><span className="al-ico-trash" /></Button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </QueryBoundary>
      <button className="add-button" onClick={() => setDialog({})}><span className="al-ico-add" />ADD RULES</button>
      {dialog ? <RuleDialog row={dialog.row} onClose={() => setDialog(null)} /> : null}
    </div>
  );
}
