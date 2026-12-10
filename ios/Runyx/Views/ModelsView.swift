import SwiftUI

/// Lists the paired PC's installed models and lets the user pick which
/// one `send()` uses -- mirrors web/src/lib/Sidebar.svelte's "Models"
/// tab. Closes a parity gap ios/README.md used to call out: the view
/// model already loaded `availableModels`, nothing let the user choose
/// a non-default one.
struct ModelsView: View {
    @Bindable var viewModel: RunyxViewModel

    var body: some View {
        NavigationStack {
            Group {
                if viewModel.availableModels.isEmpty {
                    ContentUnavailableView(
                        "No Models",
                        systemImage: "cpu",
                        description: Text("No models are installed on the paired PC yet.")
                    )
                } else {
                    List(viewModel.availableModels, id: \.self) { model in
                        Button {
                            viewModel.selectedModel = model
                        } label: {
                            HStack {
                                Text(model)
                                    .foregroundStyle(RunyxColor.text)
                                Spacer()
                                if model == viewModel.selectedModel {
                                    Image(systemName: "checkmark")
                                        .foregroundStyle(RunyxColor.accent)
                                }
                            }
                        }
                    }
                    .listStyle(.plain)
                }
            }
            .background(RunyxColor.background)
            .navigationTitle("Models")
            .navigationBarTitleDisplayMode(.inline)
        }
    }
}
