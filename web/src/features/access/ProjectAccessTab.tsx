import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Button, ErrorBanner, QueryBoundary } from '../../components/ui';
import { api } from '../../lib/api';
import { deleteAccessRules, levelLabel, listAccessRules, useInvalidateAccess, type AccessRule } from './api';
import { RuleDialog, groupRules, type RuleRow } from './RuleDialog';

type Ancestor = { id: string; name: string };

function escapeRegex(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

/** Names of the ancestors of "a/b/c": "a" and "a/b". */
export function ancestorNames(name: string): string[] {
  const parts = name.split('/');
  return parts.slice(1).map((_, index) => parts.slice(0, index + 1).join('/'));
}

async function loadAncestors(name: string): Promise<Ancestor[]> {
  const names = ancestorNames(name);
  if (names.length === 0) return [];
  const data = await api<{ projects?: Ancestor[] }>('projects.get_all_ex', {
    name: `^(?:${names.map(escapeRegex).join('|')})$`,
    only_fields: ['name'],
    search_hidden: true,
    page: 0,
    page_size: names.length,
  });
  return data.projects ?? [];
}

/** The project's Access tab: its own grants, editable, and those inherited from ancestors. */
export function ProjectAccessTab({ project }: { project: { id: string; name: string } }) {
  const invalidate = useInvalidateAccess();
  const [dialog, setDialog] = useState<{ row?: RuleRow } | null>(null);
  const [error, setError] = useState<unknown>(null);

  const ancestors = useQuery({ queryKey: ['access-ancestors', project.name], queryFn: () => loadAncestors(project.name) });
  const ancestorIds = (ancestors.data ?? []).map((item) => item.id);
  const rules = useQuery({
    queryKey: ['access-rules', 'project', project.id, ancestorIds],
    enabled: ancestors.isSuccess,
    queryFn: () => listAccessRules({ project: [project.id, ...ancestorIds] }),
  });

  const own = (rules.data ?? []).filter((rule: AccessRule) => rule.project === project.id);
  const inherited = (rules.data ?? []).filter((rule: AccessRule) => rule.project !== project.id);
  const ancestorName = (id: string) => ancestors.data?.find((item) => item.id === id)?.name ?? id;

  const remove = async (row: RuleRow) => {
    if (!window.confirm(`Remove ${levelLabel(row.level)} access for ${row.rules.map((rule) => rule.group).join(', ')}?`)) return;
    try {
      await deleteAccessRules(row.rules.map((rule) => rule.id));
      await invalidate();
    } catch (caught) {
      setError(caught);
    }
  };

  return (
    <div className="pr-form pr-form--tab access-tab">
      <ErrorBanner error={error} />
      <QueryBoundary loading={ancestors.isLoading || rules.isLoading} error={ancestors.error ?? rules.error}>
        <table className="data-table access-table" aria-label="Project access">
          <thead><tr><th>PERMISSION</th><th>GROUPS</th><th>FROM</th><th /></tr></thead>
          <tbody>
            {own.length + inherited.length === 0 ? <tr><td colSpan={4} className="cell-secondary">No rules. Everyone in the workspace can use this project.</td></tr> : null}
            {groupRules(own).map((row) => (
              <tr key={`own-${row.level}`}>
                <td>{levelLabel(row.level)}</td>
                <td><div className="tag-list">{row.rules.map((rule) => <span className="tag" key={rule.id}>{rule.group}</span>)}</div></td>
                <td className="cell-secondary">This project</td>
                <td className="row-actions">
                  <Button variant="icon" aria-label={`Edit ${levelLabel(row.level)} rule`} title="Edit" onClick={() => setDialog({ row })}><span className="al-ico-edit" /></Button>
                  <Button variant="icon" aria-label={`Remove ${levelLabel(row.level)} rule`} title="Remove" onClick={() => void remove(row)}><span className="al-ico-trash" /></Button>
                </td>
              </tr>
            ))}
            {groupRules(inherited).map((row) => (
              <tr key={`inherited-${row.project}-${row.level}`} className="access-row--inherited" aria-disabled="true">
                <td>{levelLabel(row.level)}</td>
                <td><div className="tag-list">{row.rules.map((rule) => <span className="tag" key={rule.id}>{rule.group}</span>)}</div></td>
                <td className="cell-secondary">{`Inherited from ${ancestorName(row.project)}`}</td>
                <td />
              </tr>
            ))}
          </tbody>
        </table>
      </QueryBoundary>
      <button className="add-button" onClick={() => setDialog({})}><span className="al-ico-add" />ADD RULES</button>
      {dialog ? <RuleDialog row={dialog.row} fixedProject={{ id: project.id, name: project.name }} onClose={() => setDialog(null)} /> : null}
    </div>
  );
}
