/** 将外部包的共享依赖接到管理端宿主，不复制 React 或引用宿主源码路径。 */
export function octopusHostPlugin() {
    const modules = {
        react: 'react',
        'react-dom': 'reactDom',
        'react-dom/client': 'reactDomClient',
        'react/jsx-runtime': 'jsxRuntime',
        'react/jsx-dev-runtime': 'jsxDevRuntime',
        '@octopus/extension-sdk': null,
    };
    return {
        name: 'octopus-extension-host',
        setup(build) {
            build.onResolve({ filter: /^(react(?:\/jsx-(?:dev-)?runtime)?|react-dom(?:\/client)?|@octopus\/extension-sdk)$/ },
                ({ path }) => ({ path, namespace: 'octopus-host' }));
            build.onLoad({ filter: /.*/, namespace: 'octopus-host' }, ({ path }) => ({
                loader: 'js',
                contents: `module.exports = globalThis.__OCTOPUS_EXTENSION_HOST__${modules[path] ? `.${modules[path]}` : ''};`,
            }));
        },
    };
}
