package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/scabello/one9s/internal/client"
)

type viewName string

const (
	viewVMs        viewName = "vms"
	viewHosts      viewName = "hosts"
	viewDatastores viewName = "datastores"
	viewNetworks   viewName = "networks"
	viewACLs       viewName = "acls"
	viewQuotas     viewName = "quotas"
	viewHelp       viewName = "help"
	viewAbout      viewName = "about"
)

var allViews = []viewName{viewVMs, viewHosts, viewDatastores, viewNetworks, viewACLs, viewQuotas, viewHelp}

type rootModel struct {
	client client.Client
	ctx    context.Context
	cancel context.CancelFunc

	vmList   vmListModel
	hostList hostListModel
	dsList   dsListModel
	netList  netListModel
	aclList  aclListModel
	qList    quotaListModel

	currentView viewName
	vmDetail    *client.VMDetail
	hostDetail  *client.HostDetail
	modal       modalState
	fetching    bool
	lastKey     string
	width       int
	height      int
	err         error
}

func NewRootModel(c client.Client) rootModel {
	ctx, cancel := context.WithCancel(context.Background())
	return rootModel{
		client:      c,
		ctx:         ctx,
		cancel:      cancel,
		vmList:      newVMListModel(),
		hostList:    newHostListModel(),
		dsList:      newDSListModel(),
		netList:     newNetListModel(),
		aclList:     newACLListModel(),
		qList:       newQuotaListModel(),
		currentView: viewVMs,
	}
}

func (m rootModel) Init() tea.Cmd {
	return tea.Batch(
		m.fetchVMs(),
		m.fetchHosts(),
		m.fetchDS(),
		m.fetchNetworks(),
		m.fetchACLs(),
		m.fetchQuotas(),
	)
}

func (m rootModel) refreshView() tea.Cmd {
	switch m.currentView {
	case viewVMs:
		return m.fetchVMs()
	case viewHosts:
		return m.fetchHosts()
	case viewDatastores:
		return m.fetchDS()
	case viewNetworks:
		return m.fetchNetworks()
	case viewACLs:
		return m.fetchACLs()
	case viewQuotas:
		return m.fetchQuotas()
	}
	return nil
}

func (m rootModel) fetchVMs() tea.Cmd {
	return func() tea.Msg {
		vms, err := m.client.ListVMs(m.ctx)
		return vmsFetchedMsg{vms: vms, err: err}
	}
}

func (m rootModel) fetchHosts() tea.Cmd {
	return func() tea.Msg {
		hosts, err := m.client.ListHosts(m.ctx)
		return hostsFetchedMsg{hosts: hosts, err: err}
	}
}

func (m rootModel) fetchDS() tea.Cmd {
	return func() tea.Msg {
		ds, err := m.client.ListDatastores(m.ctx)
		return datastoresFetchedMsg{datastores: ds, err: err}
	}
}

func (m rootModel) fetchNetworks() tea.Cmd {
	return func() tea.Msg {
		nets, err := m.client.ListNetworks(m.ctx)
		return networksFetchedMsg{networks: nets, err: err}
	}
}

func (m rootModel) fetchACLs() tea.Cmd {
	return func() tea.Msg {
		acls, err := m.client.ListACLs(m.ctx)
		return aclsFetchedMsg{acls: acls, err: err}
	}
}

func (m rootModel) fetchQuotas() tea.Cmd {
	return func() tea.Msg {
		q, err := m.client.ListQuotas(m.ctx)
		return quotasFetchedMsg{quotas: q, err: err}
	}
}

func (m rootModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	if m.modal.active {
		switch m.modal.modalType {
		case modalYN:
			if k, ok := msg.(tea.KeyMsg); ok {
				switch k.String() {
				case "y":
					cmd := m.modal.cmd
					m.modal.active = false
					if cmd != nil {
						return m, cmd
					}
					return m, nil
				case "n", "esc":
					m.modal.active = false
					return m, nil
				}
			}
			return m, nil

		case modalTextInput:
			if k, ok := msg.(tea.KeyMsg); ok {
				switch k.String() {
				case "enter":
					input := m.modal.input.Value()
					m.modal.active = false
					if m.modal.expecting == "" {
						if input == "" {
							m.err = fmt.Errorf("input cannot be empty")
							return m, nil
						}
						hostID := m.getSelectedHostID()
						newName := input
						return m, func() tea.Msg {
							err := m.client.HostRename(m.ctx, hostID, newName)
							return hostActionResultMsg{hostID: hostID, action: "rename", err: err}
						}
					}
					if input == m.modal.expecting {
						hostID := m.getSelectedHostID()
						return m, func() tea.Msg {
							err := m.client.HostDelete(m.ctx, hostID)
							return hostActionResultMsg{hostID: hostID, action: "delete", err: err}
						}
					}
					m.err = fmt.Errorf("expected '%s', got '%s'", m.modal.expecting, input)
					return m, nil
				case "esc":
					m.modal.active = false
					return m, nil
				default:
					var cmd tea.Cmd
					m.modal.input, cmd = m.modal.input.Update(msg)
					cmds = append(cmds, cmd)
				}
			}
			return m, tea.Batch(cmds...)

		case modalForm:
			if k, ok := msg.(tea.KeyMsg); ok {
				switch k.String() {
				case "tab":
					cur := -1
					for i := range m.modal.formFields {
						if m.modal.formFields[i].input.Focused() && !m.modal.formFields[i].isHeader {
							cur = i
							break
						}
					}
					if next := formFieldIndex(m.modal.formFields, cur, 1); next >= 0 {
						if cur >= 0 {
							m.modal.formFields[cur].input.Blur()
						}
						m.modal.formFields[next].input.Focus()
					}
					return m, nil
				case "shift+tab":
					cur := -1
					for i := range m.modal.formFields {
						if m.modal.formFields[i].input.Focused() && !m.modal.formFields[i].isHeader {
							cur = i
							break
						}
					}
					if prev := formFieldIndex(m.modal.formFields, cur, -1); prev >= 0 {
						if cur >= 0 {
							m.modal.formFields[cur].input.Blur()
						}
						m.modal.formFields[prev].input.Focus()
					}
					return m, nil
				case "y":
					values := make(map[string]string)
					for _, f := range m.modal.formFields {
						if f.isHeader {
							continue
						}
						values[f.key] = f.input.Value()
					}
					m.modal.active = false
					if m.modal.formCmd != nil {
						return m, m.modal.formCmd(values)
					}
					return m, nil
				case "n", "esc":
					m.modal.active = false
					return m, nil
				default:
					for i := range m.modal.formFields {
						if m.modal.formFields[i].input.Focused() && !m.modal.formFields[i].isHeader {
							updated, cmd := m.modal.formFields[i].input.Update(msg)
							m.modal.formFields[i].input = updated
							cmds = append(cmds, cmd)
							break
						}
					}
				}
			}
			return m, tea.Batch(cmds...)

		case modalInfo:
			if _, ok := msg.(tea.KeyMsg); ok {
				m.modal.active = false
				return m, nil
			}
			return m, nil

		case modalPicker:
			if k, ok := msg.(tea.KeyMsg); ok {
				switch k.String() {
				case "up", "k":
					if m.modal.pickerCursor > 0 {
						m.modal.pickerCursor--
					}
				case "down", "j":
					if m.modal.pickerCursor < len(m.modal.pickerItems)-1 {
						m.modal.pickerCursor++
					}
				case "enter":
					if len(m.modal.pickerItems) > 0 {
						val := m.modal.pickerItems[m.modal.pickerCursor].value
						cmd := m.modal.pickerCmd
						m.modal.active = false
						if cmd != nil {
							return m, cmd(val)
						}
					}
					m.modal.active = false
					return m, nil
				case "esc", "n":
					m.modal.active = false
				}
			}
			return m, nil
		}
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		// Clamp to safe minimums
		if m.width < 20 {
			m.width = 20
		}
		if m.height < 10 {
			m.height = 10
		}
		cw := m.contentWidth()
		panelW := cw - 4
		if panelW < 20 {
			panelW = 20
		}
		subMsg := tea.WindowSizeMsg{Width: panelW, Height: msg.Height}
		m.vmList, _ = m.vmList.Update(subMsg)
		m.hostList, _ = m.hostList.Update(subMsg)
		m.dsList, _ = m.dsList.Update(subMsg)
		m.netList, _ = m.netList.Update(subMsg)
		m.aclList, _ = m.aclList.Update(subMsg)
		m.qList, _ = m.qList.Update(subMsg)
		return m, nil

	case vmsFetchedMsg:
		m.fetching = false
		m.vmList, _ = m.vmList.Update(msg)
	case hostsFetchedMsg:
		m.fetching = false
		m.hostList, _ = m.hostList.Update(msg)
	case datastoresFetchedMsg:
		m.fetching = false
		m.dsList, _ = m.dsList.Update(msg)
	case networksFetchedMsg:
		m.fetching = false
		m.netList, _ = m.netList.Update(msg)
	case aclsFetchedMsg:
		m.fetching = false
		m.aclList, _ = m.aclList.Update(msg)
	case vmDetailFetchedMsg:
		m.vmDetail = &msg.vm

	case hostDetailFetchedMsg:
		m.hostDetail = &msg.host

	case quotasFetchedMsg:
		m.fetching = false
		m.qList, _ = m.qList.Update(msg)

	case migrateHostChosenMsg:
		vmID, hostID, hostName := msg.vmID, msg.hostID, msg.hostName
		items := []pickerItem{
			{label: "Live migration (no downtime)", value: 1},
			{label: "Cold migration (VM restarted)", value: 0},
		}
		m.modal = newPickerModal(
			fmt.Sprintf("Migrate VM to %s", hostName),
			"Choose migration mode:",
			items,
			func(live int) tea.Cmd {
				return func() tea.Msg {
					err := m.client.VMMigrate(m.ctx, vmID, hostID, live == 1)
					return actionResultMsg{resource: "vm", id: vmID, action: "migrate", err: err}
				}
			},
		)
		return m, nil

	case vmActionMsg:
		return m, m.executeVMAction(msg.id, msg.action)

	case actionResultMsg:
		if msg.err != nil {
			m.err = humanizeError(msg.action, msg.err)
		} else if msg.action == "update" && msg.resource == "quota" {
			m.err = fmt.Errorf("quota updated successfully")
		}
		switch msg.resource {
		case "quota":
			cmds = append(cmds, m.fetchQuotas())
		default:
			cmds = append(cmds, m.fetchVMs())
		}
		return m, tea.Batch(cmds...)

	case hostActionResultMsg:
		if msg.err != nil {
			m.err = humanizeError(msg.action, msg.err)
		}
		cmds = append(cmds, m.fetchHosts())
		return m, tea.Batch(cmds...)

	case errorMsg:
		m.err = msg.err
		return m, nil

	case tea.KeyMsg:
		k := msg.String()
		m.lastKey = k

		// Global keys
		switch k {
		case "q", "ctrl+c":
			m.cancel()
			return m, tea.Quit
		case "tab":
			m.cycleView(1)
			return m, nil
		case "shift+tab":
			m.cycleView(-1)
			return m, nil
		case "?":
			if m.currentView == viewHelp {
				m.currentView = viewVMs
			} else {
				m.currentView = viewHelp
			}
			return m, nil
		case "ctrl+r":
			if !m.fetching {
				m.fetching = true
				return m, m.refreshView()
			}
			return m, nil
		case "ctrl+o":
			if m.modal.active {
				return m, nil
			}
			m.modal = modalState{
				active:    true,
				modalType: modalInfo,
				title:     "about",
				message:   aboutView(),
			}
			return m, nil
		case "1":
			m.currentView = viewVMs
			m.vmDetail, m.hostDetail = nil, nil
			return m, m.fetchVMs()
		case "2":
			m.currentView = viewHosts
			m.vmDetail, m.hostDetail = nil, nil
			return m, m.fetchHosts()
		case "3":
			m.currentView = viewDatastores
			m.vmDetail, m.hostDetail = nil, nil
			return m, m.fetchDS()
		case "4":
			m.currentView = viewNetworks
			m.vmDetail, m.hostDetail = nil, nil
			return m, m.fetchNetworks()
		case "5":
			m.currentView = viewACLs
			m.vmDetail, m.hostDetail = nil, nil
			return m, m.fetchACLs()
		case "6":
			m.currentView = viewQuotas
			m.vmDetail, m.hostDetail = nil, nil
			return m, m.fetchQuotas()
		}

		// VM tab: enter to show detail
		if m.currentView == viewVMs && k == "enter" {
			vmID := m.getSelectedVMID()
			if vmID >= 0 {
				cmds = append(cmds, m.fetchVMDetail(vmID))
				return m, tea.Batch(cmds...)
			}
		}

		// VM detail: esc to go back
		if m.vmDetail != nil && k == "esc" {
			m.vmDetail = nil
			return m, nil
		}

		// Host tab: enter to show detail
		if m.currentView == viewHosts && k == "enter" {
			hostID := m.getSelectedHostID()
			if hostID >= 0 {
				cmds = append(cmds, m.fetchHostDetail(hostID))
				return m, tea.Batch(cmds...)
			}
		}

		// Host detail: esc to go back
		if m.hostDetail != nil && k == "esc" {
			m.hostDetail = nil
			return m, nil
		}

		// VM tab: terminate modal
		if m.currentView == viewVMs && k == "d" {
			vmID := m.getSelectedVMID()
			m.modal = newModal(
				"Terminate VM",
				"This will HARD delete the VM. Are you sure?",
				func() tea.Msg {
					return vmActionMsg{id: vmID, action: "terminate-hard"}
				},
			)
			return m, nil
		}

		// VM tab: undeploy modal (saves VM state in system datastore)
		if m.currentView == viewVMs && k == "U" {
			vmID := m.getSelectedVMID()
			m.modal = newModal(
				"Undeploy VM",
				"Shut down the VM and save it to the system datastore?\nYou can resume it later with 'u'.",
				func() tea.Msg {
					return vmActionMsg{id: vmID, action: "undeploy"}
				},
			)
			return m, nil
		}

		// VM tab: migrate modal with host picker
		if m.currentView == viewVMs && k == "m" {
			vmID := m.getSelectedVMID()
			if vmID < 0 {
				return m, nil
			}
			row, ok := m.getSelectedVMRow()
			if !ok {
				return m, nil
			}
			if !strings.HasPrefix(row.State, "ACTIVE") {
				m.err = fmt.Errorf("VM must be ACTIVE to migrate (current: %s)", row.State)
				return m, nil
			}
			var items []pickerItem
			for _, h := range m.hostList.hosts {
				if h.Name == row.Host {
					continue // same host
				}
				id, err := strconv.Atoi(h.ID)
				if err != nil {
					continue
				}
				items = append(items, pickerItem{
					label: fmt.Sprintf("%s (id=%s, state=%s, vms=%s)", h.Name, h.ID, h.State, h.VMs),
					value: id,
				})
			}
			if len(m.hostList.hosts) == 0 {
				m.err = fmt.Errorf("cannot list hosts: requires HOST:USE to see targets (migration also needs VM:ADMIN)")
				return m, nil
			}
			if len(items) == 0 {
				m.err = fmt.Errorf("no other hosts available (VM is already on %s)", row.Host)
				return m, nil
			}
			hostNames := map[int]string{}
			for _, h := range m.hostList.hosts {
				if id, err := strconv.Atoi(h.ID); err == nil {
					hostNames[id] = h.Name
				}
			}
			m.modal = newPickerModal(
				fmt.Sprintf("Migrate VM %s (%s)", row.Name, row.Host),
				"Select target host:",
				items,
				func(hostID int) tea.Cmd {
					return func() tea.Msg {
						return migrateHostChosenMsg{vmID: vmID, hostID: hostID, hostName: hostNames[hostID]}
					}
				},
			)
			return m, nil
		}

		// Host tab actions
		if m.currentView == viewHosts {
			hostID := m.getSelectedHostID()
			hostName := m.getSelectedHostName()

			switch k {
			case "e":
				return m, m.executeHostAction(hostID, "enable")
			case "d":
				return m, m.executeHostAction(hostID, "disable")
			case "o":
				m.modal = newModal(
					"Offline Host",
					fmt.Sprintf("Set host '%s' offline?\nThis host will stop running VMs.", hostName),
					func() tea.Msg {
						err := m.client.HostAction(m.ctx, hostID, "offline")
						return hostActionResultMsg{hostID: hostID, action: "offline", err: err}
					},
				)
				return m, nil
			case "x":
				m.modal = newTextInputModal(
					"Delete Host",
					fmt.Sprintf("Delete host '%s' from OpenNebula?", hostName),
					"yes",
					func() tea.Msg {
						err := m.client.HostDelete(m.ctx, hostID)
						return hostActionResultMsg{hostID: hostID, action: "delete", err: err}
					},
				)
				return m, nil
			case "n":
				m.modal = newTextInputModal(
					"Rename Host",
					fmt.Sprintf("Enter new name for '%s':", hostName),
					"",
					func() tea.Msg {
						newName := m.modal.input.Value()
						err := m.client.HostRename(m.ctx, hostID, newName)
						return hostActionResultMsg{hostID: hostID, action: "rename", err: err}
					},
				)
				return m, nil
			}
		}

		// Quota tab actions
		if m.currentView == viewQuotas && k == "e" {
			q := m.getSelectedQuota()
			if q.UserID < 0 {
				return m, nil
			}
			fields := quotaEditForm(q)
			current := q
			m.modal = newFormModal(
				fmt.Sprintf("Edit Quota: %s", q.Entity),
				fields,
				func(values map[string]string) tea.Cmd {
					tpl := buildQuotaTemplate(values, current)
					return func() tea.Msg {
						err := m.client.QuotaUpdate(m.ctx, current.UserID, tpl)
						return actionResultMsg{resource: "quota", id: current.UserID, action: "update", err: err}
					}
				},
			)
			return m, nil
		}
		if m.currentView == viewQuotas && k == "enter" {
			q := m.getSelectedQuota()
			if q.UserID < 0 {
				return m, nil
			}
			m.modal = modalState{
				active:    true,
				modalType: modalInfo,
				title:     "Quota detail",
				message:   quotaDetailText(q),
			}
			return m, nil
		}

		// Forward ALL keys to active sub-model
		switch m.currentView {
		case viewVMs:
			var cmd tea.Cmd
			m.vmList, cmd = m.vmList.Update(msg)
			cmds = append(cmds, cmd)
		case viewHosts:
			var cmd tea.Cmd
			m.hostList, cmd = m.hostList.Update(msg)
			cmds = append(cmds, cmd)
		case viewDatastores:
			var cmd tea.Cmd
			m.dsList, cmd = m.dsList.Update(msg)
			cmds = append(cmds, cmd)
		case viewNetworks:
			var cmd tea.Cmd
			m.netList, cmd = m.netList.Update(msg)
			cmds = append(cmds, cmd)
		case viewACLs:
			var cmd tea.Cmd
			m.aclList, cmd = m.aclList.Update(msg)
			cmds = append(cmds, cmd)
		case viewQuotas:
			var cmd tea.Cmd
			m.qList, cmd = m.qList.Update(msg)
			cmds = append(cmds, cmd)
		}
	}

	return m, tea.Batch(cmds...)
}

func (m *rootModel) cycleView(dir int) {
	for i, v := range allViews {
		if v == m.currentView {
			m.currentView = allViews[(i+dir+len(allViews))%len(allViews)]
			m.vmDetail = nil
			m.hostDetail = nil
			return
		}
	}
}

func (m *rootModel) getSelectedVMID() int {
	if m.vmList.cursor >= len(m.vmList.getFiltered()) {
		return -1
	}
	vm := m.vmList.getFiltered()[m.vmList.cursor]
	id := 0
	_, _ = fmt.Sscanf(vm.ID, "%d", &id)
	return id
}

func (m *rootModel) getSelectedVMRow() (VMRow, bool) {
	filtered := m.vmList.getFiltered()
	if m.vmList.cursor >= len(filtered) {
		return VMRow{}, false
	}
	return filtered[m.vmList.cursor], true
}

func (m *rootModel) getSelectedHostID() int {
	if m.hostList.cursor >= len(m.hostList.hosts) {
		return -1
	}
	h := m.hostList.hosts[m.hostList.cursor]
	id := 0
	_, _ = fmt.Sscanf(h.ID, "%d", &id)
	return id
}

func (m *rootModel) getSelectedHostName() string {
	if m.hostList.cursor >= len(m.hostList.hosts) {
		return ""
	}
	return m.hostList.hosts[m.hostList.cursor].Name
}

func (m *rootModel) getSelectedQuota() client.QuotaInfo {
	if m.qList.cursor >= len(m.qList.quotas) {
		return client.QuotaInfo{UserID: -1}
	}
	return m.qList.quotas[m.qList.cursor].Raw
}

func (m rootModel) executeVMAction(id int, action string) tea.Cmd {
	return func() tea.Msg {
		err := m.client.VMAction(m.ctx, id, action)
		return actionResultMsg{resource: "vm", id: id, action: action, err: err}
	}
}

func (m rootModel) fetchVMDetail(id int) tea.Cmd {
	return func() tea.Msg {
		vm, err := m.client.GetVMDetailInfo(m.ctx, id)
		if err != nil {
			return errorMsg{err: err}
		}
		return vmDetailFetchedMsg{vm: vm}
	}
}

func (m rootModel) fetchHostDetail(id int) tea.Cmd {
	return func() tea.Msg {
		host, err := m.client.GetHostDetailInfo(m.ctx, id)
		if err != nil {
			return errorMsg{err: err}
		}
		return hostDetailFetchedMsg{host: host}
	}
}

func (m rootModel) executeHostAction(id int, action string) tea.Cmd {
	return func() tea.Msg {
		var err error
		switch action {
		case "delete":
			err = m.client.HostDelete(m.ctx, id)
		default:
			err = m.client.HostAction(m.ctx, id, action)
		}
		return hostActionResultMsg{hostID: id, action: action, err: err}
	}
}

func (m rootModel) View() string {
	if m.modal.active {
		return m.renderModalView()
	}

	// Safety guard: ensure dimensions are always valid
	_, _, cw := m.layoutGuard()

	// --- Header (2 lines: title+tabs, separator) ---
	sep := separatorStyle.Render(strings.Repeat("─", max(0, cw)))

	title := appNameStyle.Render("one9s")
	tabs := strings.Join([]string{
		m.renderTab("1:VMs", m.currentView == viewVMs),
		m.renderTab("2:Hosts", m.currentView == viewHosts),
		m.renderTab("3:DS", m.currentView == viewDatastores),
		m.renderTab("4:Net", m.currentView == viewNetworks),
		m.renderTab("5:ACLs", m.currentView == viewACLs),
		m.renderTab("6:Quotas", m.currentView == viewQuotas),
		m.renderTab("?:Help", m.currentView == viewHelp),
	}, "")
	conn := connectionStyle.Render("Connected • OpenNebula")

	titleW := lipgloss.Width(title)
	tabsW := lipgloss.Width(tabs)
	connW := lipgloss.Width(conn)
	gap := cw - titleW - tabsW - connW
	if gap < 2 {
		gap = 2
	}
	line1 := title + strings.Repeat(" ", gap) + tabs + strings.Repeat(" ", max(0, cw-titleW-gap-tabsW-connW)) + conn
	header := lipgloss.JoinVertical(lipgloss.Left, line1, sep)

	// --- Error bar ---
	var errBar string
	if m.err != nil {
		msg := m.err.Error()
		if strings.HasPrefix(msg, "quota updated") {
			errBar = stateRunning.Render(" ✓ " + msg)
		} else {
			errBar = statePoweroff.Render(" ! " + msg)
		}
	}

	// --- Split view: list left + detail right (VMs and Hosts) ---
	if m.currentView == viewVMs || m.currentView == viewHosts {
		// Each panel: border(2) + padding(2) = 4 overhead
		// Two panels side by side: 8 overhead total
		avail := cw - 8
		if avail < 40 {
			avail = 40
		}
		listW := avail / 2
		detailW := avail - listW
		viewH := m.height - 10
		if viewH < 1 {
			viewH = 1
		}

		// Left: list
		var listContent string
		switch m.currentView {
		case viewVMs:
			listContent = m.vmList.View()
		case viewHosts:
			listContent = m.hostList.View()
		}
		listLines := strings.Split(listContent, "\n")
		var listVisible []string
		for i, line := range listLines {
			if i >= viewH {
				break
			}
			listVisible = append(listVisible, line)
		}
		leftPanel := panelStyle.Render(strings.Join(listVisible, "\n"))

		// Right: detail pane
		var detailContent string
		switch m.currentView {
		case viewVMs:
			if m.vmDetail != nil {
				detailContent = vmDetailView(*m.vmDetail)
			} else {
				detailContent = filterStyle.Render("Select a VM") + statusStyle.Render("\n\nPress enter on a VM\nto view details")
			}
		case viewHosts:
			if m.hostDetail != nil {
				detailContent = hostDetailView(*m.hostDetail)
			} else {
				detailContent = filterStyle.Render("Select a Host") + statusStyle.Render("\n\nPress enter on a host\nto view details")
			}
		}
		detailLines := strings.Split(detailContent, "\n")
		var detailVisible []string
		for i, line := range detailLines {
			if i >= viewH {
				break
			}
			detailVisible = append(detailVisible, clipLine(line, detailW))
		}
		rightPanel := panelStyle.Render(strings.Join(detailVisible, "\n"))

		split := lipgloss.JoinHorizontal(lipgloss.Top, leftPanel, rightPanel)

		footerSep := separatorStyle.Render(strings.Repeat("─", max(0, cw)))
		footerText := statusStyle.Render(" tab:switch • ↑↓:navigate • enter:detail • /:filter • e quota • ? help • q quit")
		footer := lipgloss.JoinVertical(lipgloss.Left, footerSep, footerText)

		lines := lipgloss.JoinVertical(lipgloss.Left, header, errBar, split, footer)
		framed := frameStyle.Render(lines)
		return lipgloss.Place(m.width, m.height, lipgloss.Left, lipgloss.Top, framed)
	}

	// --- Other tabs: single panel ---
	var content string
	switch m.currentView {
	case viewHosts:
		content = m.hostList.View()
	case viewDatastores:
		content = m.dsList.View()
	case viewNetworks:
		content = m.netList.View()
	case viewACLs:
		content = m.aclList.View()
	case viewQuotas:
		content = m.qList.View()
	case viewHelp:
		content = m.helpView()
	}

	viewH := m.height - 10
	if viewH < 1 {
		viewH = 1
	}
	lines := strings.Split(content, "\n")
	var visible []string
	for i, line := range lines {
		if i >= viewH {
			break
		}
		visible = append(visible, line)
	}
	panel := panelStyle.Render(strings.Join(visible, "\n"))

	footerSep := separatorStyle.Render(strings.Repeat("─", max(0, cw)))
	footerText := statusStyle.Render(" tab:switch • ↑↓:navigate • /:filter • ? help • q quit")
	footer := lipgloss.JoinVertical(lipgloss.Left, footerSep, footerText)

	inner := lipgloss.JoinVertical(lipgloss.Left, header, errBar, panel, footer)
	framed := frameStyle.Render(inner)
	return lipgloss.Place(m.width, m.height, lipgloss.Left, lipgloss.Top, framed)
}

func (m rootModel) renderModalView() string {
	// Calculate modal width from content
	modalContent := m.modal.View()
	modalLines := strings.Split(modalContent, "\n")

	// Find widest line in content
	maxLineW := 0
	for _, line := range modalLines {
		w := lipgloss.Width(line)
		if w > maxLineW {
			maxLineW = w
		}
	}

	// Modal width = content width + 4 padding (2 left + 2 right)
	modalW := maxLineW + 4
	// Ensure minimum width and fit in terminal
	modalW = min(modalW, m.width-2)
	if modalW < 40 {
		modalW = 40
	}

	var box strings.Builder
	box.WriteString(strings.Repeat("─", modalW))
	box.WriteString("\n")
	for _, line := range modalLines {
		w := lipgloss.Width(line)
		padRight := modalW - w - 2 // 2 for left padding
		if padRight < 0 {
			padRight = 0
		}
		box.WriteString("  " + line + strings.Repeat(" ", padRight))
		box.WriteString("\n")
	}
	box.WriteString(strings.Repeat("─", modalW))

	boxStr := box.String()
	boxLines := strings.Split(boxStr, "\n")
	totalH := len(boxLines)
	yOffset := max(0, (m.height-totalH)/2)
	xOffset := max(0, (m.width-modalW)/2)

	var screen strings.Builder
	for i := 0; i < yOffset; i++ {
		screen.WriteString("\n")
	}
	for _, line := range boxLines {
		screen.WriteString(strings.Repeat(" ", xOffset))
		screen.WriteString(line)
		screen.WriteString("\n")
	}

	return screen.String()
}

func (m rootModel) helpView() string {
	var b strings.Builder

	b.WriteString(titleStyle.Render(" one9s - Keyboard Shortcuts"))
	b.WriteString("\n\n")

	b.WriteString(tableHeader.Render("Navigation"))
	b.WriteString("\n")
	b.WriteString("  1-6       Jump to tab (VMs/Hosts/DS/Net/ACLs/Quotas)\n")
	b.WriteString("  tab       Next view\n")
	b.WriteString("  shift+tab Previous view\n")
	b.WriteString("  ↑/k       Move up\n")
	b.WriteString("  ↓/j       Move down\n")
	b.WriteString("  pgup/b    Page up\n")
	b.WriteString("  pgdn/f    Page down\n")
	b.WriteString("  g         Go to top\n")
	b.WriteString("  G         Go to bottom\n")
	b.WriteString("  /         Search/filter\n")
	b.WriteString("  esc       Clear filter\n")
	b.WriteString("\n")

	b.WriteString(tableHeader.Render("VM Actions (VMs tab only)"))
	b.WriteString("\n")
	b.WriteString("  r         Reboot (ACTIVE only)\n")
	b.WriteString("  s         Stop (ACTIVE only)\n")
	b.WriteString("  m         Migrate (ACTIVE only, pick host + live/cold)\n")
	b.WriteString("  U         Undeploy (ACTIVE only, with confirmation)\n")
	b.WriteString("  u         Resume/Start (POWEROFF/SUSPENDED/STOPPED/UNDEPLOYED)\n")
	b.WriteString("  x         Suspend (ACTIVE only)\n")
	b.WriteString("  d         Terminate (hard, any state)\n")
	b.WriteString("\n")

	b.WriteString(tableHeader.Render("VM State Filters (VMs tab only)"))
	b.WriteString("\n")
	b.WriteString("  a         Show all VMs\n")
	b.WriteString("  i         Active only\n")
	b.WriteString("  o         Stopped only\n")
	b.WriteString("  p         Poweroff only\n")
	b.WriteString("  e         Error only\n")
	b.WriteString("\n")

	b.WriteString(tableHeader.Render("Host Actions (Hosts tab only)"))
	b.WriteString("\n")
	b.WriteString("  e         Enable host\n")
	b.WriteString("  d         Disable host\n")
	b.WriteString("  o         Offline host (confirm)\n")
	b.WriteString("  x         Delete host (type 'yes')\n")
	b.WriteString("  n         Rename host (type new name)\n")
	b.WriteString("\n")

	b.WriteString(tableHeader.Render("Quota Actions (Quotas tab only)"))
	b.WriteString("\n")
	b.WriteString("  e         Edit user quota\n")
	b.WriteString("  enter     Quota detail (all datastores/networks/images)\n")
	b.WriteString("\n")

	b.WriteString(tableHeader.Render("General"))
	b.WriteString("\n")
	b.WriteString("  Ctrl+R    Refresh current view\n")
	b.WriteString("  Ctrl+O    About one9s\n")
	b.WriteString("  ?         Toggle this help\n")
	b.WriteString("\n")
	b.WriteString(tableHeader.Render("Quota Actions (Quotas tab only)"))
	b.WriteString("\n")
	b.WriteString("  e         Edit user quota (VM + per-datastore/network/image)\n")
	b.WriteString("  enter     Show full quota detail\n")
	b.WriteString("  /         Filter quotas\n")
	b.WriteString("  q         Quit\n")
	b.WriteString("\n")
	b.WriteString(tableHeader.Render("Networks tab"))
	b.WriteString("\n")
	b.WriteString("  Shows virtual networks with lease usage (used/total AR capacity)\n")
	b.WriteString("  /         Filter networks\n")

	return b.String()
}

func (m rootModel) renderTab(label string, active bool) string {
	if active {
		return tabActive.Render(label)
	}
	return tabInactive.Render(label)
}

// contentWidth returns the available width for content inside the frame.
// Frame border = 2 chars, frame padding = 2 chars (1 each side).
func (m rootModel) contentWidth() int {
	w := m.width - 4
	if w < 1 {
		w = 1
	}
	return w
}

// layoutGuard ensures all dimensions are safe and content never overflows.
// Returns corrected width, height, and content width.
// Call this at the start of every View() to prevent layout breakage.
func (m rootModel) layoutGuard() (w, h, cw int) {
	w = m.width
	h = m.height
	if w < 20 {
		w = 20
	}
	if h < 10 {
		h = 10
	}
	cw = w - 4
	if cw < 1 {
		cw = 1
	}
	return w, h, cw
}

// clipLine clips a line to maxW visible characters without adding ellipsis.
// Preserves ANSI escape sequences by walking bytes.
func clipLine(line string, maxW int) string {
	if maxW < 1 {
		return ""
	}
	if lipgloss.Width(line) <= maxW {
		return line
	}
	var buf strings.Builder
	visible := 0
	inEscape := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if ch == '\x1b' {
			inEscape = true
			buf.WriteByte(ch)
			continue
		}
		if inEscape {
			buf.WriteByte(ch)
			if (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') {
				inEscape = false
			}
			continue
		}
		if visible >= maxW {
			break
		}
		buf.WriteByte(ch)
		visible++
	}
	return buf.String()
}

// scrollLine skips the first skipW visible characters of a line (horizontal scroll).
// Preserves ANSI escape sequences.
func scrollLine(line string, skipW int) string {
	if skipW <= 0 {
		return line
	}
	var buf strings.Builder
	visible := 0
	inEscape := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if ch == '\x1b' {
			inEscape = true
			buf.WriteByte(ch)
			continue
		}
		if inEscape {
			buf.WriteByte(ch)
			if (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') {
				inEscape = false
			}
			continue
		}
		if visible >= skipW {
			buf.WriteByte(ch)
			visible++
			continue
		}
		visible++
	}
	return buf.String()
}

func humanizeError(action string, err error) error {
	msg := err.Error()
	if strings.Contains(msg, "Not authorized") || strings.Contains(msg, "Authorization") {
		return fmt.Errorf("permission denied: requires %s", permissionNeeded(action))
	}
	return err
}

func permissionNeeded(action string) string {
	switch action {
	case "reboot", "stop", "suspend", "poweroff", "resume", "undeploy":
		return "VM:MANAGE"
	case "migrate":
		return "VM:ADMIN"
	case "terminate-hard":
		return "VM:ADMIN"
	case "enable", "disable", "offline":
		return "HOST:ADMIN"
	case "delete":
		return "HOST:ADMIN"
	case "rename":
		return "HOST:ADMIN"
	case "update":
		return "Quota:ADMIN"
	}
	return "sufficient permissions"
}
