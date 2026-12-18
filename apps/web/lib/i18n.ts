import type { Locale } from './types';

export interface Messages {
  brand: string;
  navOverview: string;
  navNodes: string;
  navSettings: string;
  themeLabel: string;
  themeSystem: string;
  themeLight: string;
  themeDark: string;
  localeLabel: string;
  signOut: string;
  signingOut: string;
  setupTitle: string;
  setupSubtitle: string;
  setupTokenLabel: string;
  setupSubmit: string;
  loginTitle: string;
  loginSubtitle: string;
  emailLabel: string;
  passwordLabel: string;
  loginSubmit: string;
  submitting: string;
  overviewTitle: string;
  overviewSubtitle: string;
  nodesTitle: string;
  nodesSubtitle: string;
  nodeDetailTitle: string;
  settingsTitle: string;
  settingsSubtitle: string;
  loadedNodesLabel: string;
  partialInventory: string;
  totalNodes: string;
  onlineNodes: string;
  offlineNodes: string;
  statusOnline: string;
  statusOffline: string;
  filterAll: string;
  filterOnline: string;
  filterOffline: string;
  searchPlaceholder: string;
  refresh: string;
  refreshing: string;
  loadMore: string;
  emptyNodes: string;
  emptyFilteredNodes: string;
  backToNodes: string;
  lastSeen: string;
  neverSeen: string;
  capabilities: string;
  noCapabilities: string;
  hostColumn: string;
  nodeColumn: string;
  statusColumn: string;
  platformColumn: string;
  lastSeenColumn: string;
  capabilitiesColumn: string;
  metricsTitle: string;
  metricsWindowLabel: string;
  window5m: string;
  window15m: string;
  window60m: string;
  window360m: string;
  window1440m: string;
  window10080m: string;
  window43200m: string;
  perMinuteAverages: string;
  perHourAverages: string;
  cpuUsage: string;
  memoryUsage: string;
  diskUsage: string;
  networkRates: string;
  networkRx: string;
  networkTx: string;
  chartView: string;
  tableView: string;
  noMetrics: string;
  noSeriesData: string;
  missingGapNote: string;
  latestSample: string;
  recordedAtColumn: string;
  unavailableValue: string;
  revokeNode: string;
  revokingNode: string;
  revokeConfirm: string;
  revokedMessage: string;
  agentCertificate: string;
  certValidUntil: string;
  certExpiringSoon: string;
  certRevoked: string;
  certInactive: string;
  enrollmentTitle: string;
  enrollmentSubtitle: string;
  enrollmentNameLabel: string;
  enrollmentNamePlaceholder: string;
  enrollmentReadOnly: string;
  enrollmentSubmit: string;
  enrollmentResultLabel: string;
  enrollmentExpiresLabel: string;
  copyToken: string;
  copied: string;
  sessionTitle: string;
  sessionSubtitle: string;
  userIdLabel: string;
  roleLabel: string;
  organizationLabel: string;
  preferencesTitle: string;
  preferencesSubtitle: string;
  errorSetupUnavailable: string;
  errorUnexpected: string;
  autoRefreshFailed: string;
  nodeNotFound: string;
  latestSummary: string;
  textureLabel: string;
  navMembers: string;
  membersTitle: string;
  membersSubtitle: string;
  membersReadOnly: string;
  roleOwner: string;
  roleAdministrator: string;
  roleOperator: string;
  roleViewer: string;
  inviteTitle: string;
  inviteSubtitle: string;
  inviteSubmit: string;
  inviteLinkLabel: string;
  copyLink: string;
  pendingInvitationsTitle: string;
  noPendingInvitations: string;
  revokeInvitation: string;
  revokeInvitationConfirm: string;
  membersListTitle: string;
  memberColumn: string;
  roleColumn: string;
  actionsColumn: string;
  memberActive: string;
  memberDisabled: string;
  youBadge: string;
  disableMember: string;
  enableMember: string;
  disableMemberConfirm: string;
  changeRoleLabel: string;
  inviteAcceptTitle: string;
  inviteAcceptSubtitle: string;
  inviteAcceptFor: string;
  confirmPasswordLabel: string;
  passwordHint: string;
  passwordMismatch: string;
  inviteAcceptSubmit: string;
  inviteChecking: string;
  inviteInvalid: string;
  inviteMissingToken: string;
  loginInvitedNotice: string;
}

const en: Messages = {
  brand: 'InfraVey',
  navOverview: 'Overview',
  navNodes: 'Nodes',
  navSettings: 'Settings',
  themeLabel: 'Theme',
  themeSystem: 'System',
  themeLight: 'Light',
  themeDark: 'Dark',
  localeLabel: 'Language',
  signOut: 'Sign out',
  signingOut: 'Signing out…',
  setupTitle: 'Initialize InfraVey',
  setupSubtitle: 'Create the first administrator account using the setup token from the core server logs.',
  setupTokenLabel: 'Setup token',
  setupSubmit: 'Complete setup',
  loginTitle: 'Sign in to InfraVey',
  loginSubtitle: 'Authenticate with your administrator or operator credentials.',
  emailLabel: 'Email',
  passwordLabel: 'Password',
  loginSubmit: 'Sign in',
  submitting: 'Working…',
  overviewTitle: 'Fleet overview',
  overviewSubtitle: 'Live inventory and health reported by connected core nodes.',
  nodesTitle: 'Nodes',
  nodesSubtitle: 'Registered hosts and current reachability from the core API.',
  nodeDetailTitle: 'Node telemetry',
  settingsTitle: 'Settings & session',
  settingsSubtitle: 'Active authenticated session, enrollment tokens, and display preferences.',
  loadedNodesLabel: 'Loaded nodes',
  totalNodes: 'Total nodes',
  partialInventory: 'Counts and filters reflect loaded nodes only. Load more to see the rest.',
  onlineNodes: 'Online',
  offlineNodes: 'Offline',
  statusOnline: 'Online',
  statusOffline: 'Offline',
  filterAll: 'All',
  filterOnline: 'Online',
  filterOffline: 'Offline',
  searchPlaceholder: 'Filter by name, hostname, OS, or arch…',
  refresh: 'Refresh',
  refreshing: 'Refreshing…',
  loadMore: 'Load more',
  emptyNodes: 'No nodes are enrolled yet. Issue an enrollment token in Settings to register your first agent.',
  emptyFilteredNodes: 'No loaded nodes match this filter.',
  backToNodes: 'All nodes',
  lastSeen: 'Last seen',
  neverSeen: 'Never',
  capabilities: 'Capabilities',
  noCapabilities: 'None reported',
  hostColumn: 'Hostname',
  nodeColumn: 'Node',
  statusColumn: 'Status',
  platformColumn: 'Platform',
  lastSeenColumn: 'Last seen',
  capabilitiesColumn: 'Capabilities',
  metricsTitle: 'Telemetry',
  metricsWindowLabel: 'Window',
  window5m: 'Last 5 min',
  window15m: 'Last 15 min',
  window60m: 'Last 60 min',
  window360m: 'Last 6 h',
  window1440m: 'Last 24 h',
  window10080m: 'Last 7 d',
  window43200m: 'Last 30 d',
  perMinuteAverages: '1-minute averages',
  perHourAverages: '1-hour averages',
  cpuUsage: 'CPU utilization',
  memoryUsage: 'Memory utilization',
  diskUsage: 'Disk utilization',
  networkRates: 'Network throughput',
  networkRx: 'Inbound (RX)',
  networkTx: 'Outbound (TX)',
  chartView: 'Chart',
  tableView: 'Table',
  noMetrics: 'No metric samples were returned for this window.',
  noSeriesData: 'No values reported in this window.',
  missingGapNote: 'Gaps indicate missing or null samples.',
  latestSample: 'Latest',
  recordedAtColumn: 'Recorded at',
  unavailableValue: '—',
  revokeNode: 'Revoke node credential',
  revokingNode: 'Revoking…',
  revokeConfirm: 'Revoke credentials for this node? The agent will no longer be able to authenticate.',
  revokedMessage: 'Node credential revoked.',
  agentCertificate: 'Agent certificate',
  certValidUntil: 'valid until {date}',
  certExpiringSoon: 'expires {date}. Automatic renewal may be failing; check the agent logs.',
  certRevoked: 'Revoked',
  certInactive: 'No active certificate. Revoke and re-enroll this node.',
  enrollmentTitle: 'Agent enrollment',
  enrollmentSubtitle: 'Create a single-use enrollment token for a new node agent.',
  enrollmentNameLabel: 'Node name',
  enrollmentNamePlaceholder: 'prod-web-01',
  enrollmentReadOnly:'Your role has read-only access. Ask an owner or administrator to issue enrollment tokens.',
  enrollmentSubmit: 'Generate token',
  enrollmentResultLabel: 'Enrollment token',
  enrollmentExpiresLabel: 'Expires at',
  copyToken: 'Copy token',
  copied: 'Copied',
  sessionTitle: 'Current session',
  sessionSubtitle: 'Verified server-side from /api/v1/auth/me.',
  userIdLabel: 'User ID',
  roleLabel: 'Role',
  organizationLabel: 'Organization ID',
  preferencesTitle: 'Interface preferences',
  preferencesSubtitle: 'Stored in browser cookies so server renders match your language and theme.',
  errorSetupUnavailable: 'Unable to reach the core API right now.',
  errorUnexpected: 'Request failed.',
  autoRefreshFailed: 'Automatic refresh failed: {error} The data shown may be out of date; retrying.',
  nodeNotFound: 'This node could not be loaded or does not exist.',
  latestSummary: 'Latest telemetry summary',
  textureLabel: 'Accessible lines pattern',
  navMembers: 'Members',
  membersTitle: 'Members',
  membersSubtitle: 'Invite people and manage their roles. You can only grant or change roles below your own.',
  membersReadOnly: 'Only owners and administrators can manage members.',
  roleOwner: 'Owner',
  roleAdministrator: 'Administrator',
  roleOperator: 'Operator',
  roleViewer: 'Viewer',
  inviteTitle: 'Invite a member',
  inviteSubtitle: 'Creates a single-use link. Share it privately: whoever opens it can create this account until it expires.',
  inviteSubmit: 'Create invitation link',
  inviteLinkLabel: 'Invitation link for {email} (shown only once)',
  copyLink: 'Copy link',
  pendingInvitationsTitle: 'Pending invitations',
  noPendingInvitations: 'No pending invitations.',
  revokeInvitation: 'Revoke',
  revokeInvitationConfirm: 'Revoke the invitation for {email}? Its link will stop working.',
  membersListTitle: 'Accounts',
  memberColumn: 'Member',
  roleColumn: 'Role',
  actionsColumn: 'Actions',
  memberActive: 'Active',
  memberDisabled: 'Disabled',
  youBadge: 'You',
  disableMember: 'Disable',
  enableMember: 'Enable',
  disableMemberConfirm: 'Disable {email}? They are signed out immediately and cannot sign in until re-enabled.',
  changeRoleLabel: 'Role for {email}',
  inviteAcceptTitle: 'Accept invitation',
  inviteAcceptSubtitle: 'Set a password to create your InfraVey account.',
  inviteAcceptFor: 'Invited as {role}. This link expires {date}.',
  confirmPasswordLabel: 'Confirm password',
  passwordHint: '12–128 characters.',
  passwordMismatch: 'Passwords do not match.',
  inviteAcceptSubmit: 'Create account',
  inviteChecking: 'Checking invitation…',
  inviteInvalid: 'This invitation link is invalid, already used, revoked or expired. Ask an administrator for a new one.',
  inviteMissingToken: 'Open the full invitation link you received; it ends with #token=….',
  loginInvitedNotice: 'Your account is ready. Sign in with your new password.',
};

const ko: Messages = {
  brand: 'InfraVey',
  navOverview: '개요',
  navNodes: '노드',
  navSettings: '설정',
  themeLabel: '테마',
  themeSystem: '시스템',
  themeLight: '라이트',
  themeDark: '다크',
  localeLabel: '언어',
  signOut: '로그아웃',
  signingOut: '로그아웃 중…',
  setupTitle: 'InfraVey 초기 설정',
  setupSubtitle: 'Core 서버 로그에 출력된 설정 토큰으로 첫 관리자 계정을 생성하세요.',
  setupTokenLabel: '설정 토큰',
  setupSubmit: '초기 설정 완료',
  loginTitle: 'InfraVey 로그인',
  loginSubtitle: '관리자 또는 운영자 계정으로 인증하세요.',
  emailLabel: '이메일',
  passwordLabel: '비밀번호',
  loginSubmit: '로그인',
  submitting: '처리 중…',
  overviewTitle: '전체 현황',
  overviewSubtitle: 'Core API에 등록된 노드의 실시간 상태와 목록입니다.',
  nodesTitle: '노드',
  nodesSubtitle: '등록된 호스트와 현재 연결 상태를 확인합니다.',
  nodeDetailTitle: '노드 텔레메트리',
  settingsTitle: '설정 및 세션',
  settingsSubtitle: '현재 인증 세션, 에이전트 등록 토큰 발급 및 화면 설정을 관리합니다.',
  loadedNodesLabel: '불러온 노드',
  totalNodes: '전체 노드',
  partialInventory: '개수와 필터는 불러온 노드에만 적용됩니다. 나머지 노드를 보려면 더 불러오세요.',
  onlineNodes: '온라인',
  offlineNodes: '오프라인',
  statusOnline: '온라인',
  statusOffline: '오프라인',
  filterAll: '전체',
  filterOnline: '온라인',
  filterOffline: '오프라인',
  searchPlaceholder: '이름, 호스트명, OS 또는 아키텍처 검색…',
  refresh: '새로고침',
  refreshing: '새로고침 중…',
  loadMore: '더 불러오기',
  emptyNodes: '아직 등록된 노드가 없습니다. 설정에서 등록 토큰을 발급해 첫 에이전트를 연결하세요.',
  emptyFilteredNodes: '조건에 맞는 노드가 없습니다.',
  backToNodes: '전체 노드',
  lastSeen: '마지막 수신',
  neverSeen: '기록 없음',
  capabilities: '기능',
  noCapabilities: '보고된 기능 없음',
  hostColumn: '호스트명',
  nodeColumn: '노드',
  statusColumn: '상태',
  platformColumn: '플랫폼',
  lastSeenColumn: '마지막 수신',
  capabilitiesColumn: '기능',
  metricsTitle: '텔레메트리',
  metricsWindowLabel: '조회 구간',
  window5m: '최근 5분',
  window15m: '최근 15분',
  window60m: '최근 60분',
  window360m: '최근 6시간',
  window1440m: '최근 24시간',
  window10080m: '최근 7일',
  window43200m: '최근 30일',
  perMinuteAverages: '1분 평균',
  perHourAverages: '1시간 평균',
  cpuUsage: 'CPU 사용률',
  memoryUsage: '메모리 사용률',
  diskUsage: '디스크 사용률',
  networkRates: '네트워크 전송률',
  networkRx: '수신 (RX)',
  networkTx: '송신 (TX)',
  chartView: '차트',
  tableView: '표',
  noMetrics: '이 구간에 반환된 메트릭 샘플이 없습니다.',
  noSeriesData: '이 구간에 수집된 값이 없습니다.',
  missingGapNote: '빈 구간은 누락 또는 null 샘플을 의미합니다.',
  latestSample: '최신',
  recordedAtColumn: '수집 시각',
  unavailableValue: '—',
  revokeNode: '노드 자격 증명 폐기',
  revokingNode: '폐기 중…',
  revokeConfirm: '이 노드의 자격 증명을 폐기하시겠습니까? 에이전트 인증이 즉시 차단됩니다.',
  revokedMessage: '노드 자격 증명이 폐기되었습니다.',
  agentCertificate: 'Agent 인증서',
  certValidUntil: '{date}까지 유효',
  certExpiringSoon: '{date}에 만료됩니다. 자동 갱신이 실패하고 있을 수 있으니 Agent 로그를 확인하세요.',
  certRevoked: '폐기됨',
  certInactive: '유효한 인증서가 없습니다. 이 노드를 폐기한 뒤 다시 등록하세요.',
  enrollmentTitle: '에이전트 등록',
  enrollmentSubtitle: '새 노드 에이전트용 일회성 등록 토큰을 생성합니다.',
  enrollmentNameLabel: '노드 이름',
  enrollmentNamePlaceholder: 'prod-web-01',
  enrollmentReadOnly:'읽기 전용 권한의 계정입니다. 소유자 또는 관리자에게 등록 토큰 발급을 요청하세요.',
  enrollmentSubmit: '토큰 발급',
  enrollmentResultLabel: '등록 토큰',
  enrollmentExpiresLabel: '만료 시각',
  copyToken: '토큰 복사',
  copied: '복사됨',
  sessionTitle: '현재 세션',
  sessionSubtitle: '/api/v1/auth/me 응답에서 확인된 세션 정보입니다.',
  userIdLabel: '사용자 ID',
  roleLabel: '역할',
  organizationLabel: '조직 ID',
  preferencesTitle: '화면 설정',
  preferencesSubtitle: '언어와 테마를 쿠키에 저장해 서버 렌더링과 동기화합니다.',
  errorSetupUnavailable: '현재 Core API에 연결할 수 없습니다.',
  errorUnexpected: '요청 처리에 실패했습니다.',
  autoRefreshFailed: '자동 새로고침 실패: {error} 표시된 정보가 최신이 아닐 수 있으며 계속 다시 시도합니다.',
  nodeNotFound: '노드를 불러올 수 없거나 존재하지 않습니다.',
  latestSummary: '최신 메트릭 요약',
  textureLabel: '접근성 빗금 패턴',
  navMembers: '구성원',
  membersTitle: '구성원 관리',
  membersSubtitle: '사용자를 초대하고 역할을 관리합니다. 자신보다 낮은 역할만 부여하거나 변경할 수 있습니다.',
  membersReadOnly: '구성원은 소유자와 관리자만 관리할 수 있습니다.',
  roleOwner: '소유자',
  roleAdministrator: '관리자',
  roleOperator: '운영자',
  roleViewer: '조회자',
  inviteTitle: '구성원 초대',
  inviteSubtitle: '일회용 링크를 만듭니다. 링크를 가진 사람은 만료 전까지 이 계정을 만들 수 있으니 비공개로 전달하세요.',
  inviteSubmit: '초대 링크 만들기',
  inviteLinkLabel: '{email} 초대 링크 (한 번만 표시)',
  copyLink: '링크 복사',
  pendingInvitationsTitle: '대기 중인 초대',
  noPendingInvitations: '대기 중인 초대가 없습니다.',
  revokeInvitation: '취소',
  revokeInvitationConfirm: '{email} 초대를 취소하시겠습니까? 초대 링크가 더 이상 동작하지 않습니다.',
  membersListTitle: '계정 목록',
  memberColumn: '구성원',
  roleColumn: '역할',
  actionsColumn: '작업',
  memberActive: '활성',
  memberDisabled: '비활성',
  youBadge: '나',
  disableMember: '비활성화',
  enableMember: '활성화',
  disableMemberConfirm: '{email} 계정을 비활성화하시겠습니까? 즉시 로그아웃되며 다시 활성화하기 전까지 로그인할 수 없습니다.',
  changeRoleLabel: '{email}의 역할',
  inviteAcceptTitle: '초대 수락',
  inviteAcceptSubtitle: '비밀번호를 설정해 InfraVey 계정을 만드세요.',
  inviteAcceptFor: '{role} 역할로 초대되었습니다. 이 링크는 {date}에 만료됩니다.',
  confirmPasswordLabel: '비밀번호 확인',
  passwordHint: '12–128자.',
  passwordMismatch: '비밀번호가 일치하지 않습니다.',
  inviteAcceptSubmit: '계정 만들기',
  inviteChecking: '초대 확인 중…',
  inviteInvalid: '초대 링크가 올바르지 않거나 이미 사용·취소·만료되었습니다. 관리자에게 새 링크를 요청하세요.',
  inviteMissingToken: '받은 초대 링크 전체를 여세요. 링크는 #token=…으로 끝납니다.',
  loginInvitedNotice: '계정이 만들어졌습니다. 새 비밀번호로 로그인하세요.',
};

const dictionaries: Record<Locale, Messages> = { en, ko };

export function getMessages(locale: Locale): Messages {
  return dictionaries[locale];
}

const ROLE_KEYS = {
  owner: 'roleOwner',
  administrator: 'roleAdministrator',
  operator: 'roleOperator',
  viewer: 'roleViewer',
} as const;

/** Localized role name; unknown roles are shown as returned by the API. */
export function roleName(messages: Messages, role: string): string {
  const key = ROLE_KEYS[role as keyof typeof ROLE_KEYS];
  return key ? messages[key] : role;
}

/** Replaces {name} placeholders. */
export function fill(template: string, values: Record<string, string>): string {
  return template.replace(/\{(\w+)\}/g, (match, name: string) => values[name] ?? match);
}
