import SwiftUI

/// Runyx Code, laid out like the Claude app's Code tab: the PC this phone
/// drives, pinned sessions, recent sessions, and a "Nouvelle session"
/// composer at the bottom. Sessions run on the PC (internal/codesession);
/// this screen only starts, follows and approves them.
struct CodeView: View {
    @Bindable var viewModel: RunyxViewModel

    @State private var status: CodeStatusInfo?
    @State private var sessions: [CodeSession] = []
    @State private var error: String?
    @State private var draft = ""
    @State private var project = ""
    @State private var creating = false
    @State private var opened: CodeSession?
    @State private var confirmNewDevice = false
    @FocusState private var composerFocused: Bool

    private var pinned: [CodeSession] { sessions.filter(\.pinned) }
    private var recent: [CodeSession] { sessions.filter { !$0.pinned } }

    var body: some View {
        List {
            if let error {
                Text(error)
                    .font(.footnote)
                    .foregroundStyle(RunyxColor.error)
                    .listRowBackground(Color.clear)
            }

            Section("Appareils") {
                if let host = viewModel.paired?.host {
                    HStack(spacing: 14) {
                        Image(systemName: "desktopcomputer")
                            .font(.title3)
                            .foregroundStyle(RunyxColor.text)
                            .frame(width: 28)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(host)
                                .foregroundStyle(RunyxColor.text)
                            Text(status?.enabled == false ? "Runyx Code désactivé sur ce PC" : "Connecté · TLS épinglé")
                                .font(.footnote)
                                .foregroundStyle(RunyxColor.textMuted)
                        }
                        Spacer()
                        Circle()
                            .fill(status == nil ? RunyxColor.textMuted : .green)
                            .frame(width: 8, height: 8)
                            .accessibilityHidden(true)
                    }
                }
                Button {
                    confirmNewDevice = true
                } label: {
                    Label("Ajouter un appareil", systemImage: "plus")
                        .foregroundStyle(RunyxColor.text)
                }
            }

            if status?.enabled == false {
                Section {
                    ContentUnavailableView(
                        "Runyx Code est désactivé",
                        systemImage: "chevron.left.forwardslash.chevron.right",
                        description: Text("Sur le PC, mets agent_work_dir dans config.toml : le dossier qui contient tes projets. Les sessions ne pourront jamais en sortir.")
                    )
                }
                .listRowBackground(Color.clear)
            }

            if !pinned.isEmpty {
                Section("Épinglés") {
                    ForEach(pinned) { session in row(session) }
                }
            }

            Section("Sessions récentes") {
                if recent.isEmpty && status?.enabled == true {
                    Text("Aucune session. Écris ce que Runyx doit faire dans un projet de ton PC.")
                        .font(.subheadline)
                        .foregroundStyle(RunyxColor.textMuted)
                }
                ForEach(recent) { session in row(session) }
            }
        }
        .listStyle(.insetGrouped)
        .scrollContentBackground(.hidden)
        .background(RunyxColor.background)
        .navigationTitle("Code")
        .navigationBarTitleDisplayMode(.large)
        .navigationDestination(for: CodeSession.self) { session in
            CodeSessionView(viewModel: viewModel, sessionID: session.id, initialTitle: session.title)
        }
        .navigationDestination(item: $opened) { session in
            CodeSessionView(viewModel: viewModel, sessionID: session.id, initialTitle: session.title)
        }
        .safeAreaInset(edge: .bottom) {
            if status?.enabled == true { composer }
        }
        .confirmationDialog("Ajouter un appareil", isPresented: $confirmNewDevice, titleVisibility: .visible) {
            Button("Appairer un autre PC", role: .destructive) { viewModel.unpair() }
            Button("Annuler", role: .cancel) {}
        } message: {
            Text("Pour l'instant, Runyx iOS pilote un seul PC à la fois : appairer un autre PC remplacera \(viewModel.paired?.host ?? "celui-ci").")
        }
        .task { await pollList() }
        .refreshable { await load() }
    }

    // MARK: - Rows

    private func row(_ session: CodeSession) -> some View {
        NavigationLink(value: session) {
            HStack(alignment: .center, spacing: 12) {
                VStack(alignment: .leading, spacing: 3) {
                    Text(session.title)
                        .font(.body.weight(.medium))
                        .foregroundStyle(RunyxColor.text)
                        .lineLimit(1)
                    Text(session.subtitle)
                        .font(.subheadline)
                        .foregroundStyle(RunyxColor.textMuted)
                        .lineLimit(1)
                }
                Spacer(minLength: 8)
                if session.isWaiting {
                    Image(systemName: "hand.raised")
                        .foregroundStyle(RunyxColor.accent)
                        .accessibilityLabel("Vous attend")
                } else if session.isRunning {
                    MascotView(state: .working, pixelSize: 1.5)
                } else if session.status == "error" {
                    MascotView(state: .error, pixelSize: 1.5)
                }
            }
            .padding(.vertical, 4)
        }
        .swipeActions(edge: .leading) {
            Button(session.pinned ? "Désépingler" : "Épingler") { pin(session, !session.pinned) }
                .tint(RunyxColor.accent)
        }
        .swipeActions(edge: .trailing) {
            Button("Supprimer", role: .destructive) { delete(session) }
        }
    }

    // MARK: - Composer

    private var composer: some View {
        GlassEffectContainer(spacing: 8) {
            HStack(spacing: 10) {
                Menu {
                    Section("Projet") {
                        Picker("Projet", selection: $project) {
                            ForEach(status?.projects ?? [], id: \.self) { name in
                                Text(name.isEmpty ? "Dossier racine" : name).tag(name)
                            }
                        }
                    }
                    Section("Modèle") {
                        Picker("Modèle", selection: Binding(
                            get: { viewModel.selectedModel ?? "" },
                            set: { viewModel.selectedModel = $0 }
                        )) {
                            ForEach(viewModel.availableModels, id: \.self) { Text($0).tag($0) }
                        }
                    }
                } label: {
                    circle("plus", foreground: RunyxColor.text)
                }
                .accessibilityLabel("Projet et modèle")

                VStack(alignment: .leading, spacing: 1) {
                    TextField("Nouvelle session", text: $draft, axis: .vertical)
                        .lineLimit(1...5)
                        .focused($composerFocused)
                        .accessibilityIdentifier("code-composer")
                    Text("\(project.isEmpty ? "Dossier racine" : project) · \(viewModel.selectedModel ?? "aucun modèle")")
                        .font(.caption2)
                        .foregroundStyle(RunyxColor.textMuted)
                        .lineLimit(1)
                }

                Button {
                    create()
                } label: {
                    circle("arrow.up",
                           foreground: canCreate ? RunyxColor.accentContrast : RunyxColor.textMuted,
                           tint: canCreate ? RunyxColor.accent : nil)
                }
                .buttonStyle(.plain)
                .disabled(!canCreate)
                .accessibilityLabel("Lancer la session")
            }
            .padding(10)
            .glassEffect(in: .rect(cornerRadius: 26))
        }
        .padding(.horizontal, 12)
        .padding(.bottom, 8)
    }

    private var canCreate: Bool {
        !creating && viewModel.selectedModel != nil && !draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    private func circle(_ name: String, foreground: Color, tint: Color? = nil) -> some View {
        Image(systemName: name)
            .font(.body.weight(.semibold))
            .foregroundStyle(foreground)
            .frame(width: 34, height: 34)
            .glassEffect(tint.map { Glass.regular.tint($0).interactive() } ?? Glass.regular.interactive(), in: .circle)
    }

    // MARK: - Data

    private func load() async {
        guard let client = viewModel.currentClient() else { return }
        do {
            let info = try await client.codeStatus()
            status = info
            if !info.projects.contains(project) { project = info.projects.first ?? "" }
            if info.enabled {
                sessions = try await client.codeSessions()
            }
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
    }

    /// Refreshes the list every few seconds while the screen is shown, so
    /// "Vous attend" appears without pulling to refresh.
    private func pollList() async {
        while !Task.isCancelled {
            await load()
            try? await Task.sleep(for: .seconds(4))
        }
    }

    private func create() {
        guard let client = viewModel.currentClient(), let model = viewModel.selectedModel else { return }
        let prompt = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        creating = true
        Task {
            defer { creating = false }
            do {
                let session = try await client.createCodeSession(project: project, model: model, prompt: prompt)
                draft = ""
                composerFocused = false
                await load()
                opened = session
            } catch {
                self.error = error.localizedDescription
            }
        }
    }

    private func pin(_ session: CodeSession, _ pinned: Bool) {
        guard let client = viewModel.currentClient() else { return }
        Task {
            try? await client.pinCodeSession(id: session.id, pinned: pinned)
            await load()
        }
    }

    private func delete(_ session: CodeSession) {
        guard let client = viewModel.currentClient() else { return }
        Task {
            try? await client.deleteCodeSession(id: session.id)
            await load()
        }
    }
}
