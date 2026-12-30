const classifierApiProviderRegistry = new Map();
function wrapClassify(api, classify) {
    return (model, context, options) => {
        if (model.api !== api) {
            throw new Error(`Mismatched api: ${model.api} expected ${api}`);
        }
        return classify(model, context, options);
    };
}
export function registerClassifierApiProvider(provider, sourceId) {
    classifierApiProviderRegistry.set(provider.api, {
        provider: {
            api: provider.api,
            classify: wrapClassify(provider.api, provider.classify),
        },
        sourceId,
    });
}
export function getClassifierApiProvider(api) {
    return classifierApiProviderRegistry.get(api)?.provider;
}
//# sourceMappingURL=classifier-api-registry.js.map