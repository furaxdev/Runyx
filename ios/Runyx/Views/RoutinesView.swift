import SwiftUI

/// Routines: prompts the PC runs on its own on a schedule (see
/// internal/routines). Each run is a single chat completion -- no tools.
struct RoutinesView: View {
    @Bindable var viewModel: RunyxViewModel
    @State private var routines: [Routine] = []
    @State private var loaded = false
    @State private var error: String?
    @State private var showNew = false

    var body: some View {
        List {
            if let error {
                Text(error)
                    .font(.footnote)
                    .foregroundStyle(RunyxColor.error)
            }
            if loaded && routines.isEmpty {
                ContentUnavailableView(
                    "Aucune routine",
                    systemImage: "clock.arrow.circlepath",
                    description: Text("Une routine envoie un prompt à un modèle de ton PC à heure fixe, par exemple un résumé chaque matin.")
                )
                .listRowSeparator(.hidden)
            }
            ForEach(routines) { routine in
                NavigationLink(value: routine) {
                    RoutineRow(routine: routine)
                }
                .swipeActions(edge: .leading) {
                    Button(routine.enabled ? "Désactiver" : "Activer") {
                        setEnabled(routine, !routine.enabled)
                    }
                    .tint(routine.enabled ? .orange : .green)
                }
            }
            .onDelete(perform: delete)
        }
        .listStyle(.plain)
        .navigationTitle("Routines")
        .navigationBarTitleDisplayMode(.inline)
        .navigationDestination(for: Routine.self) { routine in
            RoutineDetailView(viewModel: viewModel, routine: routine)
        }
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button {
                    showNew = true
                } label: {
                    Image(systemName: "plus")
                }
                .accessibilityLabel("Nouvelle routine")
            }
        }
        .sheet(isPresented: $showNew) {
            NewRoutineView(viewModel: viewModel) {
                Task { await load() }
            }
        }
        .task { await load() }
        .refreshable { await load() }
    }

    private func load() async {
        guard let client = viewModel.currentClient() else { return }
        do {
            routines = try await client.listRoutines()
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
        loaded = true
    }

    private func setEnabled(_ routine: Routine, _ enabled: Bool) {
        guard let client = viewModel.currentClient() else { return }
        Task {
            do {
                try await client.setRoutineEnabled(id: routine.id, enabled: enabled)
            } catch {
                self.error = error.localizedDescription
            }
            await load()
        }
    }

    private func delete(at offsets: IndexSet) {
        guard let client = viewModel.currentClient() else { return }
        let doomed = offsets.map { routines[$0] }
        Task {
            for routine in doomed {
                try? await client.deleteRoutine(id: routine.id)
            }
            await load()
        }
    }
}

private struct RoutineRow: View {
    let routine: Routine

    var body: some View {
        HStack {
            VStack(alignment: .leading, spacing: 2) {
                Text(routine.name)
                    .foregroundStyle(RunyxColor.text)
                Text("\(scheduleDescription(routine.cronExpr)) · \(routine.model)")
                    .font(.caption)
                    .foregroundStyle(RunyxColor.textMuted)
                    .lineLimit(1)
            }
            Spacer()
            Text(routine.enabled ? "Activée" : "En pause")
                .font(.caption)
                .foregroundStyle(routine.enabled ? RunyxColor.accent : RunyxColor.textMuted)
        }
    }
}

/// Common schedules, so nobody has to write cron by hand. The PC refuses
/// anything firing more often than every 5 minutes.
private let schedulePresets: [(label: String, cron: String)] = [
    ("Tous les jours à 8 h", "0 8 * * *"),
    ("Tous les jours à 18 h", "0 18 * * *"),
    ("En semaine à 9 h", "0 9 * * 1-5"),
    ("Chaque lundi à 9 h", "0 9 * * 1"),
    ("Toutes les heures", "0 * * * *"),
]

private func scheduleDescription(_ cron: String) -> String {
    schedulePresets.first { $0.cron == cron }?.label ?? cron
}

private struct RoutineDetailView: View {
    @Bindable var viewModel: RunyxViewModel
    let routine: Routine
    @State private var runs: [RoutineRun] = []
    @State private var message: String?

    var body: some View {
        List {
            Section("Prompt") {
                Text(routine.prompt)
                    .foregroundStyle(RunyxColor.text)
                LabeledContent("Modèle", value: routine.model)
                LabeledContent("Planning", value: scheduleDescription(routine.cronExpr))
            }
            Section {
                Button("Lancer maintenant") { runNow() }
                if let message {
                    Text(message)
                        .font(.footnote)
                        .foregroundStyle(RunyxColor.textMuted)
                }
            }
            Section("Exécutions") {
                if runs.isEmpty {
                    Text("Pas encore d'exécution.")
                        .foregroundStyle(RunyxColor.textMuted)
                }
                ForEach(runs) { run in
                    VStack(alignment: .leading, spacing: 4) {
                        Text(run.startedAt)
                            .font(.caption)
                            .foregroundStyle(RunyxColor.textMuted)
                        if run.error.isEmpty {
                            Text(run.output)
                                .foregroundStyle(RunyxColor.text)
                                .textSelection(.enabled)
                        } else {
                            Text(run.error)
                                .foregroundStyle(RunyxColor.error)
                        }
                    }
                }
            }
        }
        .navigationTitle(routine.name)
        .navigationBarTitleDisplayMode(.inline)
        .task { await loadRuns() }
        .refreshable { await loadRuns() }
    }

    private func loadRuns() async {
        guard let client = viewModel.currentClient() else { return }
        runs = (try? await client.routineRuns(id: routine.id)) ?? []
    }

    private func runNow() {
        guard let client = viewModel.currentClient() else { return }
        Task {
            do {
                try await client.runRoutineNow(id: routine.id)
                message = "Lancée sur le PC. Tire vers le bas pour voir le résultat."
            } catch {
                message = error.localizedDescription
            }
        }
    }
}

private struct NewRoutineView: View {
    @Bindable var viewModel: RunyxViewModel
    let onCreated: () -> Void
    @Environment(\.dismiss) private var dismiss

    @State private var name = ""
    @State private var prompt = ""
    @State private var model = ""
    @State private var cron = schedulePresets[0].cron
    @State private var customCron = ""
    @State private var useCustom = false
    @State private var error: String?
    @State private var saving = false

    private var effectiveCron: String { useCustom ? customCron.trimmingCharacters(in: .whitespaces) : cron }
    private var canSave: Bool {
        !name.trimmingCharacters(in: .whitespaces).isEmpty
            && !prompt.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            && !model.isEmpty && !effectiveCron.isEmpty && !saving
    }

    var body: some View {
        NavigationStack {
            Form {
                Section("Nom") {
                    TextField("Résumé du matin", text: $name)
                }
                Section("Prompt") {
                    TextField("Ce que le modèle doit faire…", text: $prompt, axis: .vertical)
                        .lineLimit(3...8)
                }
                Section("Modèle") {
                    Picker("Modèle", selection: $model) {
                        ForEach(viewModel.availableModels, id: \.self) { Text($0).tag($0) }
                    }
                }
                Section {
                    Picker("Planning", selection: $cron) {
                        ForEach(schedulePresets, id: \.cron) { preset in
                            Text(preset.label).tag(preset.cron)
                        }
                    }
                    .disabled(useCustom)
                    Toggle("Expression cron personnalisée", isOn: $useCustom)
                    if useCustom {
                        TextField("*/30 * * * *", text: $customCron)
                            .font(.body.monospaced())
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                    }
                } header: {
                    Text("Planning")
                } footer: {
                    Text("5 champs cron standard ; pas plus souvent que toutes les 5 minutes.")
                }
                if let error {
                    Text(error)
                        .foregroundStyle(RunyxColor.error)
                }
            }
            .navigationTitle("Nouvelle routine")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Annuler") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Créer") { save() }
                        .disabled(!canSave)
                }
            }
            .onAppear {
                if model.isEmpty { model = viewModel.selectedModel ?? viewModel.availableModels.first ?? "" }
            }
        }
    }

    private func save() {
        guard let client = viewModel.currentClient() else { return }
        saving = true
        error = nil
        Task {
            do {
                try await client.createRoutine(
                    name: name.trimmingCharacters(in: .whitespaces),
                    cronExpr: effectiveCron,
                    prompt: prompt.trimmingCharacters(in: .whitespacesAndNewlines),
                    model: model
                )
                onCreated()
                dismiss()
            } catch {
                self.error = error.localizedDescription
            }
            saving = false
        }
    }
}
