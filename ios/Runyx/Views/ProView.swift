import SwiftUI

/// « Runyx Pro »: shows the PC's plan and the offers. Subscribing from
/// the phone will go through in-app purchase; until then the button
/// only explains it (the PC's web page handles Stripe).
struct ProView: View {
    @Bindable var viewModel: RunyxViewModel
    @State private var status: AccountStatus?
    @State private var plans: [CloudPlan] = []
    @State private var error: String?
    @State private var notice: String?

    var body: some View {
        List {
            Section {
                Text("Faire tourner des modèles sur ton PC reste gratuit, sans compte. Runyx Pro ajoute des services en ligne, en option.")
                    .font(.subheadline)
                    .foregroundStyle(RunyxColor.textMuted)
            }
            if let error {
                Text(error)
                    .font(.footnote)
                    .foregroundStyle(RunyxColor.error)
            }
            if let status {
                Section("Ton compte") {
                    if !status.enabled {
                        Text("Le compte Runyx n'est pas activé sur ce PC. Active-le dans les réglages web de ton PC (Runyx Pro).")
                    } else if !status.signedIn {
                        Text("Pas connecté. Connecte-toi depuis les réglages web de ton PC.")
                    } else {
                        LabeledContent("E-mail", value: status.email ?? "")
                        LabeledContent("Formule", value: planName(status.plan))
                        if let renews = status.renewsAt {
                            LabeledContent("Renouvellement", value: String(renews.prefix(10)))
                        }
                    }
                }
                .accessibilityIdentifier("pro-status")
            }
            ForEach(plans) { plan in
                Section {
                    VStack(alignment: .leading, spacing: 6) {
                        HStack {
                            Text(plan.name).font(.headline)
                            Spacer()
                            Text(plan.priceLabel).foregroundStyle(RunyxColor.textMuted)
                        }
                        ForEach(plan.features, id: \.self) { feature in
                            Text("· " + feature.label).font(.subheadline)
                        }
                    }
                    if plan.monthlyCents > 0 {
                        if status?.plan == plan.id {
                            Text("Ta formule actuelle").foregroundStyle(RunyxColor.textMuted)
                        } else {
                            Button("S'abonner") {
                                notice = "L'achat dans l'app arrive bientôt. En attendant, abonne-toi depuis les réglages web de ton PC."
                            }
                        }
                    }
                }
            }
            if let notice {
                Text(notice).font(.footnote).foregroundStyle(RunyxColor.textMuted)
            }
        }
        .navigationTitle("Runyx Pro")
        .navigationBarTitleDisplayMode(.inline)
        .refreshable { await load() }
        .task { await load() }
    }

    private func planName(_ id: String) -> String {
        plans.first { $0.id == id }?.name ?? (id == "free" ? "Gratuit" : id)
    }

    private func load() async {
        guard let client = viewModel.currentClient() else { return }
        error = nil
        do {
            status = try await client.accountStatus()
            if status?.enabled == true {
                plans = try await client.accountPlans()
            }
        } catch {
            self.error = "Impossible de lire le compte : \(error.localizedDescription)"
        }
    }
}
