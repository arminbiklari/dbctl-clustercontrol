import React, { useState, useMemo } from 'react';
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

  const allNodes = clusterStatus?.nodes || [];

  // Schema operations should target the master node only — replicas may return stale DDL.
  const masterNodes = useMemo(
    () => allNodes.filter(n => n.is_master),
    [allNodes]
  );
  const availableNodes = masterNodes.length > 0 ? masterNodes : allNodes;
  const selectedHostname = hostname || availableNodes[0]?.hostname || '';

  const { data: schemas, isLoading: schemasLoading, error: schemasError } = useQuery({
    queryKey: ['schemas', cluster, selectedHostname],
    queryFn: () => schemaAPI.listSchemas(cluster, selectedHostname),
    enabled: !!cluster && !!selectedHostname,
  });

  const {
    data: tables,
    isLoading: tablesLoading,
    error: tablesError,
  } = useQuery({
    queryKey: ['tables', cluster, selectedHostname, selectedDb],
    queryFn: () => schemaAPI.listTables(cluster, selectedHostname, selectedDb!),
    enabled: !!cluster && !!selectedHostname && !!selectedDb,
  });

  const { data: indexes, isLoading: indexesLoading } = useQuery({
    queryKey: ['indexes', cluster, selectedHostname, selectedDb, selectedTable],
    queryFn: () => schemaAPI.getIndexes(cluster, selectedHostname, selectedDb!, selectedTable!),
    enabled: !!cluster && !!selectedHostname && !!selectedDb && !!selectedTable && activeTab === 'indexes',
  });

  const { data: ddl, isLoading: ddlLoading } = useQuery({
    queryKey: ['ddl', cluster, selectedHostname, selectedDb, selectedTable],
    queryFn: () => schemaAPI.getTableDDL(cluster, selectedHostname, selectedDb!, selectedTable!),
    // Fixed: was using !!hostname (raw state, starts as '') — must use !!selectedHostname
    enabled: !!cluster && !!selectedHostname && !!selectedDb && !!selectedTable && activeTab === 'ddl',
  });

  const filteredTables = (tables || []).filter(t =>
    t.name.toLowerCase().includes(searchTables.toLowerCase())
  );

  if (!clusterStatus && !schemasLoading) {
    return <div className="p-4 text-db-muted">Loading cluster info...</div>;
  }

  if (availableNodes.length === 0 && clusterStatus) {
    return <div className="p-4 text-db-muted">No nodes available</div>;
  }

  return (
    <div className="flex flex-col h-full gap-4 p-4">
      {/* Header row */}
      <div className="flex items-center justify-between flex-shrink-0">
        <h2 className="text-xl font-bold text-gray-100">Schema Explorer</h2>
        <div className="flex items-center gap-2">
          {masterNodes.length === 0 && allNodes.length > 0 && (
            <span className="text-xs text-yellow-400 bg-yellow-900/30 px-2 py-1 rounded">
              No master detected — showing all nodes
            </span>
          )}
          {masterNodes.length > 0 && (
            <span className="text-xs text-green-400 bg-green-900/30 px-2 py-1 rounded">
              Master only
            </span>
          )}
          <select
            value={selectedHostname}
            onChange={(e) => {
              setHostname(e.target.value);
              setSelectedDb(null);
              setSelectedTable(null);
            }}
            className="px-3 py-1 bg-gray-700 border border-gray-600 rounded text-gray-100 text-sm"
          >
            {availableNodes.map((n) => (
              <option key={n.hostname} value={n.hostname}>
                {n.hostname}{n.is_master ? ' (master)' : ''}
              </option>
            ))}
          </select>
        </div>
      </div>

      {/* Three-column panel */}
      <div className="grid grid-cols-3 gap-4 flex-1 min-h-0">

        {/* Databases Panel */}
        <div className="bg-gray-800 rounded border border-gray-700 flex flex-col min-h-0">
          <div className="bg-gray-900 border-b border-gray-700 p-3 font-semibold text-gray-100 flex-shrink-0">
            Databases
          </div>
          <div className="flex-1 overflow-y-auto p-2">
            {schemasLoading && (
              <div className="text-gray-400 text-sm p-2">Loading databases...</div>
            )}
            {schemasError && (
              <div className="text-red-400 text-sm p-2">
                Failed to load databases
              </div>
            )}
            {!schemasLoading && !schemasError && schemas?.length === 0 && (
              <div className="text-gray-500 text-sm p-2">No databases found</div>
            )}
            {schemas?.map(s => (
              <button
                key={s.name}
                onClick={() => {
                  setSelectedDb(s.name);
                  setSelectedTable(null);
                  setSearchTables('');
                }}
                className={`w-full text-left px-3 py-2 rounded mb-1 text-sm ${
                  selectedDb === s.name
                    ? 'bg-blue-600 text-white'
                    : 'text-gray-300 hover:bg-gray-700'
                }`}
              >
                <span className="mr-1">🗄</span> {s.name}
              </button>
            ))}
          </div>
        </div>

        {/* Tables Panel */}
        <div className="bg-gray-800 rounded border border-gray-700 flex flex-col min-h-0">
          <div className="bg-gray-900 border-b border-gray-700 p-3 font-semibold text-gray-100 flex-shrink-0">
            Tables
            {selectedDb && <span className="text-gray-400 font-normal ml-2 text-sm">— {selectedDb}</span>}
          </div>

          {!selectedDb ? (
            <div className="flex items-center justify-center flex-1 text-gray-500 text-sm px-4 text-center">
              Select a database to view tables
            </div>
          ) : (
            <>
              <div className="flex-shrink-0 px-2 pt-2">
                <input
                  type="text"
                  placeholder="Search tables..."
                  value={searchTables}
                  onChange={(e) => setSearchTables(e.target.value)}
                  className="w-full px-2 py-1 bg-gray-700 border border-gray-600 rounded text-gray-100 text-sm"
                />
              </div>
              <div className="flex-1 overflow-y-auto p-2">
                {tablesLoading && (
                  <div className="text-gray-400 text-sm p-2">Loading tables...</div>
                )}
                {tablesError && (
                  <div className="text-red-400 text-sm p-2">
                    Failed to load tables
                  </div>
                )}
                {!tablesLoading && !tablesError && filteredTables.length === 0 && (
                  <div className="text-gray-500 text-sm p-2">
                    {searchTables ? 'No tables match your search' : 'No tables found'}
                  </div>
                )}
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
                    <span className="mr-1">📋</span> {t.name}
                    <div className="text-xs text-gray-400">{t.row_count.toLocaleString()} rows</div>
                  </button>
                ))}
              </div>
            </>
          )}
        </div>

        {/* Details Panel */}
        <div className="bg-gray-800 rounded border border-gray-700 flex flex-col min-h-0">
          {!selectedTable ? (
            <div className="flex items-center justify-center h-full text-gray-500 text-sm px-4 text-center">
              {selectedDb ? 'Select a table to view details' : 'Select a database, then a table'}
            </div>
          ) : (
            <>
              <div className="bg-gray-900 border-b border-gray-700 p-3 font-semibold text-gray-100 flex-shrink-0">
                {selectedDb}.{selectedTable}
              </div>

              {/* Tabs */}
              <div className="flex border-b border-gray-700 flex-shrink-0">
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

              {/* Tab Content */}
              <div className="flex-1 overflow-y-auto p-3">
                {activeTab === 'stats' && (
                  <>
                    {tablesLoading && <div className="text-gray-400 text-sm">Loading stats...</div>}
                    {tables && (() => {
                      const t = tables.find(t => t.name === selectedTable);
                      if (!t) return null;
                      return (
                        <div className="space-y-2 text-sm">
                          <StatRow label="Engine" value={t.engine} />
                          <StatRow label="Rows (approx)" value={t.row_count.toLocaleString()} />
                          <StatRow label="Avg Row Length" value={`${t.avg_row_length} B`} />
                          <StatRow label="Data Size" value={`${t.data_length_mb.toFixed(2)} MB`} />
                          <StatRow label="Index Size" value={`${t.index_length_mb.toFixed(2)} MB`} />
                          <StatRow
                            label="Total Size"
                            value={`${(t.data_length_mb + t.index_length_mb).toFixed(2)} MB`}
                            highlight
                          />
                          <StatRow label="Free Space" value={`${t.free_length_mb.toFixed(2)} MB`} />
                          <StatRow label="Collation" value={t.collation} />
                          {t.comment && <StatRow label="Comment" value={t.comment} />}
                        </div>
                      );
                    })()}
                  </>
                )}

                {activeTab === 'indexes' && (
                  <>
                    {indexesLoading && <div className="text-gray-400 text-sm">Loading indexes...</div>}
                    {indexes && (
                      <div className="space-y-2">
                        {indexes.length === 0 ? (
                          <div className="text-gray-500 text-sm">No indexes found</div>
                        ) : (
                          indexes.map((idx, i) => (
                            <div key={i} className="bg-gray-700 p-2 rounded text-xs space-y-0.5">
                              <div className="font-semibold text-gray-200 flex items-center gap-2">
                                {idx.key_name}
                                {idx.key_name === 'PRIMARY' && (
                                  <span className="text-yellow-400 text-xs bg-yellow-900/30 px-1 rounded">PK</span>
                                )}
                                {idx.non_unique === 0 && idx.key_name !== 'PRIMARY' && (
                                  <span className="text-blue-400 text-xs bg-blue-900/30 px-1 rounded">UNIQUE</span>
                                )}
                              </div>
                              <div className="text-gray-300">{idx.column_name}</div>
                              <div className="text-gray-500">
                                {idx.index_type} · Cardinality: {idx.cardinality.toLocaleString()}
                                {idx.visible === 'YES' ? '' : ' · INVISIBLE'}
                              </div>
                            </div>
                          ))
                        )}
                      </div>
                    )}
                  </>
                )}

                {activeTab === 'ddl' && (
                  <>
                    {ddlLoading && <div className="text-gray-400 text-sm">Loading DDL...</div>}
                    {ddl && (
                      <pre className="bg-gray-900 p-3 rounded text-xs overflow-auto whitespace-pre-wrap text-green-300 font-mono leading-relaxed">
                        {ddl.ddl}
                      </pre>
                    )}
                  </>
                )}
              </div>
            </>
          )}
        </div>
      </div>
    </div>
  );
};

interface StatRowProps {
  label: string;
  value: string;
  highlight?: boolean;
}

function StatRow({ label, value, highlight }: StatRowProps) {
  return (
    <div className={`flex justify-between items-center py-1 border-b border-gray-700 last:border-0 ${highlight ? 'text-blue-300' : 'text-gray-200'}`}>
      <span className="text-gray-400">{label}</span>
      <span className="font-mono">{value}</span>
    </div>
  );
}
