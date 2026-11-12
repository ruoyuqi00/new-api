/*
Copyright (C) 2025 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  Banner,
  Button,
  Input,
  Radio,
  RadioGroup,
  Table,
  TextArea,
  Typography,
} from '@douyinfe/semi-ui';
import { IconCopy, IconDelete, IconPlus } from '@douyinfe/semi-icons';
import { useTranslation } from 'react-i18next';
import { API, copy, showError, showSuccess } from '../../../helpers';
import {
  mergeToolPriceRows,
  parseToolPrices,
  toolPriceRowsToObject,
  toolPricesToRows,
} from '../../../../../shared/tool-prices';

const OPTION_KEY = 'tool_price_setting.prices';
const { Text } = Typography;

function ToolPriceEditor({ configuration, onSaved }) {
  const { t } = useTranslation();
  const [rows, setRows] = useState(() =>
    toolPricesToRows(configuration.overrides),
  );
  const [mode, setMode] = useState('visual');
  const [jsonText, setJsonText] = useState(() =>
    JSON.stringify(configuration.overrides, null, 2),
  );
  const [saving, setSaving] = useState(false);
  const nextRow = useRef(0);
  const draft = useMemo(() => {
    try {
      return {
        prices:
          mode === 'json'
            ? parseToolPrices(jsonText)
            : toolPriceRowsToObject(rows),
        error: '',
      };
    } catch (error) {
      return { prices: null, error: error.message };
    }
  }, [jsonText, mode, rows]);
  const displayedRows = useMemo(
    () => mergeToolPriceRows(configuration.defaults, rows),
    [configuration.defaults, rows],
  );

  const updateRow = (row, field, value) => {
    if (row.inherited) {
      const newRow = {
        id: row.id,
        key: row.key,
        price: row.price,
        [field]: value,
      };
      setRows((current) => [...current, newRow]);
      return;
    }
    setRows((current) =>
      current.map((entry) =>
        entry.id === row.id ? { ...entry, [field]: value } : entry,
      ),
    );
  };
  const toggleMode = (value) => {
    if (!draft.prices) return;
    if (value === 'json') setJsonText(JSON.stringify(draft.prices, null, 2));
    else setRows(toolPricesToRows(draft.prices));
    setMode(value);
  };
  const save = async () => {
    if (!draft.prices) return;
    setSaving(true);
    try {
      const response = await API.put('/api/option/', {
        key: OPTION_KEY,
        value: JSON.stringify(draft.prices),
      });
      if (!response.data.success) {
        throw new Error(response.data.message || t('保存失败'));
      }
      showSuccess(t('保存成功'));
      onSaved({ ...configuration, overrides: draft.prices });
    } catch (error) {
      showError(error.message);
    } finally {
      setSaving(false);
    }
  };
  const columns = [
    {
      title: t('工具标识'),
      dataIndex: 'key',
      render: (_, row) => (
        <Input
          aria-label={t('工具标识')}
          value={row.key}
          readOnly={row.inherited || row.id.startsWith('default:')}
          disabled={saving}
          placeholder='tool_search:claude-opus*'
          onChange={(value) => updateRow(row, 'key', value)}
        />
      ),
    },
    {
      title: t('Price (USD/1K billable units)'),
      width: 180,
      render: (_, row) => (
        <Input
          aria-label={t('Price (USD/1K billable units)')}
          type='number'
          min={0}
          step='any'
          value={row.price}
          disabled={saving}
          onChange={(value) => updateRow(row, 'price', value)}
        />
      ),
    },
    {
      title: t('Source'),
      width: 100,
      render: (_, row) => (row.inherited ? t('Inherited') : t('Override')),
    },
    {
      title: t('操作'),
      width: 70,
      render: (_, row) => (
        <Button
          icon={<IconDelete />}
          theme='borderless'
          type='danger'
          disabled={row.inherited || saving}
          aria-label={t('Delete override')}
          onClick={() =>
            setRows((current) => current.filter((entry) => entry.id !== row.id))
          }
        />
      ),
    },
  ];
  return (
    <div style={{ maxWidth: 900 }}>
      <Banner
        type='info'
        description={
          <>
            <p>
              {t(
                'Tool surcharges use actual upstream usage. Prices are in USD per 1,000 billable units and use the request group ratio.',
              )}
            </p>
            <p>
              {t(
                'Most tools use reported calls. x_search_posts uses posts, x_search_profiles uses profiles. code_execution uses reported requests, not container time.',
              )}
            </p>
            <p>
              {t(
                'Set a price to 0 to disable that surcharge. Token charges still apply. Unpriced local tools have no additional call fee.',
              )}
            </p>
            <p>
              {t(
                'Model overrides use tool_name:model-prefix*. The longest matching prefix takes priority, including a price of 0.',
              )}
            </p>
            <p>
              {t(
                'Inherited prices come from the server. Editing creates an override; deleting an override restores inheritance. JSON contains overrides only.',
              )}
            </p>
          </>
        }
        style={{ marginBottom: 16 }}
      />
      <RadioGroup
        type='button'
        size='small'
        value={mode}
        disabled={!!draft.error || saving}
        onChange={(event) => toggleMode(event.target.value)}
        style={{ marginBottom: 12 }}
      >
        <Radio value='visual'>{t('可视化')}</Radio>
        <Radio value='json'>JSON</Radio>
      </RadioGroup>
      {mode === 'visual' ? (
        <Table
          dataSource={displayedRows}
          columns={columns}
          pagination={false}
          size='small'
          rowKey='id'
        />
      ) : (
        <TextArea
          aria-label={t('Tool price overrides JSON')}
          value={jsonText}
          disabled={saving}
          onChange={setJsonText}
          autosize={{ minRows: 12, maxRows: 24 }}
          style={{ fontFamily: 'monospace' }}
        />
      )}
      {draft.error && (
        <Text role='alert' type='danger'>
          {t(draft.error)}
        </Text>
      )}
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, marginTop: 12 }}>
        {mode === 'visual' && (
          <Button
            icon={<IconPlus />}
            disabled={saving}
            onClick={() => {
              const row = {
                id: `new:${++nextRow.current}`,
                key: '',
                price: '0',
              };
              setRows((current) => [...current, row]);
            }}
          >
            {t('Add override')}
          </Button>
        )}
        {mode === 'json' && (
          <Button icon={<IconCopy />} onClick={() => copy(jsonText, t('JSON'))}>
            {t('复制')}
          </Button>
        )}
        <Button
          theme='borderless'
          disabled={saving}
          onClick={() => {
            setRows([]);
            setJsonText('{}');
          }}
        >
          {t('恢复默认')}
        </Button>
        <Button
          theme='solid'
          type='primary'
          loading={saving}
          disabled={!!draft.error}
          onClick={save}
          style={{ marginLeft: 'auto' }}
        >
          {t('保存')}
        </Button>
      </div>
    </div>
  );
}

export default function ToolPriceSettings({ options }) {
  const { t } = useTranslation();
  const [configuration, setConfiguration] = useState(null);
  const [failed, setFailed] = useState(false);
  const [loadAttempt, setLoadAttempt] = useState(0);
  const optionValue = options?.[OPTION_KEY];
  useEffect(() => {
    const controller = new AbortController();
    setFailed(false);
    API.get('/api/option/tool-prices', {
      signal: controller.signal,
      disableDuplicate: true,
    })
      .then((response) => {
        if (!response.data.success) throw new Error();
        if (!controller.signal.aborted) setConfiguration(response.data.data);
      })
      .catch(() => {
        if (!controller.signal.aborted) setFailed(true);
      });
    return () => controller.abort();
  }, [optionValue, loadAttempt]);
  if (failed) {
    return (
      <Banner
        type='danger'
        description={
          <>
            {t('Unable to load tool prices')}{' '}
            <Button onClick={() => setLoadAttempt((current) => current + 1)}>
              {t('Retry')}
            </Button>
          </>
        }
      />
    );
  }
  if (!configuration) return <p>{t('加载中...')}</p>;
  return (
    <ToolPriceEditor
      key={JSON.stringify(configuration)}
      configuration={configuration}
      onSaved={setConfiguration}
    />
  );
}
