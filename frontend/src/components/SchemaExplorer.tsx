import React, { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { schemaAPI, clustersAPI } from '@/api/endpoints';

interface SchemaExplorerProps {
  cluster: string;
}

type TabType = 'stats' | 'indexes' | 'ddl';

export const SchemaExplorer: React.FC<SchemaExplorerProps> = ({ cluster }) => {
  const [hostname, setHostname] = useState<string>('');
  const [selectedDb, setSelectedDb] = useState<string | null>(null);
  const [selectedTable, setSelectedTable] = useState<string | null>(null);
  const [activeTab, setActiveTab] = useState<TabType>('stats');
  const [searchTables, setSearchTables] = useState('');

  const { data: clusterStatus } = useQuery({
    queryKey: ['cluster-status', cluster],
    queryFn: () => clustersAPI.status(cluster),
    enabled: !!cluster,
  });

  const nodes = clusterStatus?.nodes || [];
  const selectedHostname = hostname || nodes[0]?.hostname || '';

  const { data: schemas } = useQuery({
    queryKey: ['schemas', cluster, selectedHostname],
    queryFn: () => schemaAPI.listSchemas(cluster, selectedHostname),
    enabled: !!cluster && !!selectedHostname,
  });

  const { data: tables } = useQuery({
    queryKey: ['tables', cluster, selectedHostname, selectedDb],
    queryFn: () => schemaAPI.listTables(cluster, selectedHostname, selectedDb!),
    enabled: !!cluster && !!selectedHostname && !!selectedDb,
  });

  const { data: indexes } = useQuery({
    queryKey: ['indexes', cluster, selectedHostname, selectedDb, selectedTable],
    queryFn: () => schemaAPI.getIndexes(cluster, selectedHostname, selectedDb!, selectedTable!),
    enabled: !!cluster && !!selectedHostname && !!selectedDb && !!selectedTable && activeTab === 'indexes',
  });

  const { data: ddl } = useQuery({
    queryKey: ['ddl', cluster, hostname, selectedDb, selectedTable],
    queryFn: () => schemaAPI.getTableDDL(cluster, selectedHostname, selectedDb!, selectedTable!),
    enabled: !!cluster && !!hostname && !!selectedDb && !!selectedTable && activeTab === 'ddl',
  });

  const filteredTables = (tables || []).filter(t =>
    t.name.toLowerCase().includes(searchTables.toLowerCase())
  );

  if (!selectedHostname) {
    return <div className="p-4 text-db-muted">No nodes available</div>;
  }

  return (
    <div className="space-y-4 p-4">
      <div className="flex items-center justify-between">
        <h2 className="text-xl font-bold text-gray-100">Schema Explorer</h2>
        <select
          value={hostname}
          onChange={(e) => setHostname(e.target.value)}
          className="px-3 py-1 bg-gray-700 border border-gray-600 rounded text-gray-100 text-sm"
        >
          {nodes.map((n) => (
            <option key={n.hostname} value={n.hostname}>
              {n.hostname}
            </option>
          ))}
        </select>
      </div>
      <div className="grid grid-cols-3 gap-4 flex-1 overflow-hidden">
      {/* Databases Panel */}
      <div className="bg-gray-800 rounded border border-gray-700 flex flex-col">
        <div className="bg-gray-900 border-b border-gray-700 p-3 font-semibold text-gray-100">
          Databases
        </div>
        <div className="flex-1 overflow-y-auto p-2">
          {schemas?.map(s => (
            <button
              key={s.name}
              onClick={() => {
                setSelectedDb(s.name);
                setSelectedTable(null);
              }}
              className={`w-full text-left px-3 py-2 rounded mb-1 text-sm ${
                selectedDb === s.name
                  ? 'bg-blue-600 text-white'
                  : 'text-gray-300 hover:bg-gray-700'
              }`}
            >
              📊 {s.name}
            </button>
          ))}
        </div>
      </div>

      {/* Tables Panel */}
      <div className="bg-gray-800 rounded border border-gray-700 flex flex-col">
        <div className="bg-gray-900 border-b border-gray-700 p-3 font-semibold text-gray-100">
          Tables
        </div>
        <input
          type="text"
          placeholder="Search tables..."
          value={searchTables}
          onChange={(e) => setSearchTables(e.target.value)}
          className="m-2 px-2 py-1 bg-gray-700 border border-gray-600 rounded text-gray-100 text-sm"
        />
        <div className="flex-1 overflow-y-auto p-2">
          {filteredTables.map(t => (
            <button
              key={t.name}
              onClick={() => setSelectedTable(t.name)}
              className={`w-full text-left px-3 py-2 rounded mb-1 text-sm ${
                selectedTable === t.name
                  ? 'bg-blue-600 text-white'
                  : 'text-gray-300 hover:bg-gray-700'
              }`}
            >
              📋 {t.name}
              <div className="text-xs text-gray-400">{t.row_count.toLocaleString()} rows</div>
            </button>
          ))}
        </div>
      </div>

      {/* Details Panel */}
      <div className="bg-gray-800 rounded border border-gray-700 flex flex-col">
        {selectedTable ? (
          <>
            <div className="bg-gray-900 border-b border-gray-700 p-3 font-semibold text-gray-100">
              {selectedDb}.{selectedTable}
            </div>

            {/* Tabs */}
            <div className="flex border-b border-gray-700 bg-gray-750">
              {(['stats', 'indexes', 'ddl'] as TabType[]).map(tab => (
                <button
                  key={tab}
                  onClick={() => setActiveTab(tab)}
                  className={`px-4 py-2 text-sm font-semibold ${
                    activeTab === tab
                      ? 'border-b-2 border-blue-500 text-blue-400'
                      : 'text-gray-400 hover:text-gray-300'
                  }`}
                >
                  {tab.charAt(0).toUpperCase() + tab.slice(1)}
                </button>
              ))}
            </div>

            {/* Content */}
            <div className="flex-1 overflow-y-auto p-3">
              {activeTab === 'stats' && tables && (
                <div className="space-y-2">
                  {tables
                    .filter(t => t.name === selectedTable)
                    .map(t => (
                      <div key={t.name} className="space-y-1 text-sm">
                        <div className="text-gray-200">
                          <span className="font-semibold">Engine:</span> {t.engine}
                        </div>
                        <div className="text-gray-200">
                          <span className="font-semibold">Rows:</span> {t.row_count.toLocaleString()}
                        </div>
                        <div className="text-gray-200">
                          <span className="font-semibold">Data Size:</span> {t.data_length_mb.toFixed(2)} MB
                        </div>
                        <div className="text-gray-200">
                          <span className="font-semibold">Index Size:</span> {t.index_length_mb.toFixed(2)} MB
                        </div>
                        <div className="text-gray-200">
                          <span className="font-semibold">Free Space:</span> {t.free_length_mb.toFixed(2)} MB
                        </div>
                        <div className="text-gray-200">
                          <span className="font-semibold">Collation:</span> {t.collation}
                        </div>
                        {t.comment && (
                          <div className="text-gray-200">
                            <span className="font-semibold">Comment:</span> {t.comment}
                          </div>
                        )}
                      </div>
                    ))}
                </div>
              )}

              {activeTab === 'indexes' && indexes && (
                <div className="space-y-2">
                  {indexes.length > 0 ? (
                    indexes.map((idx, i) => (
                      <div key={i} className="bg-gray-700 p-2 rounded text-xs">
                        <div className="font-semibold text-gray-200">{idx.key_name}</div>
                        <div className="text-gray-400">{idx.column_name}</div>
                        <div className="text-gray-500">
                          {idx.index_type} | Cardinality: {idx.cardinality}
                        </div>
                      </div>
                    ))
                  ) : (
                    <div className="text-gray-400">No indexes</div>
                  )}
                </div>
              )}

              {activeTab === 'ddl' && ddl && (
                <pre className="bg-gray-900 p-2 rounded text-xs overflow-auto whitespace-pre-wrap text-gray-300">
                  {ddl.ddl}
                </pre>
              )}
            </div>
          </>
        ) : (
          <div className="flex items-center justify-center h-full text-gray-400">
            Select a table to view details
          </div>
        )}
      </div>
      </div>
    </div>
  );
};
