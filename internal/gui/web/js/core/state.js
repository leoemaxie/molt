// Shared state and the description of the two flows.

export const state = {
  info: null,
  bundle: "",
  plan: null,
  exact: false,
  skip: new Set(),
  flow: null, // "old", "new" or null on the home page
  step: -1,
};

// Each step is [label, route name].
export const FLOWS = {
  old: {
    title: "Moving out",
    steps: [
      ["Scan", "scan"],
      ["Health check", "health"],
      ["Choose", "choose"],
      ["Done", "done"],
    ],
  },
  new: {
    title: "Setting up",
    steps: [
      ["Open bundle", "open"],
      ["Review", "review"],
      ["Install", "install"],
    ],
  },
};
