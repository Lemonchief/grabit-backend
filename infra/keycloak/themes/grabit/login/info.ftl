<!DOCTYPE html>
<html lang="${(locale.currentLanguageTag)!'ru'}">
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1, shrink-to-fit=no">
    <title>GrabIt</title>
    <link rel="stylesheet" href="${url.resourcesPath}/css/grabit.css">
</head>
<body>
<div class="page-wrap">

    <div class="brand">
        <span class="brand-name">GrabIt</span>
    </div>

    <div class="card">
        <span class="status-icon">✅</span>
        <div class="status-title">
            <#if message?has_content>${message.summary}<#else>Готово</#if>
        </div>

        <#if requiredActions?? && requiredActions?has_content>
            <div class="status-body">
                <#list requiredActions as action>
                    <p>${action}</p>
                </#list>
            </div>
        </#if>

        <#if skipLink??>
        <#else>
            <#if pageRedirectUri?has_content>
                <a href="${pageRedirectUri}" class="btn-primary">Продолжить</a>
            <#elseif actionUri?has_content>
                <a href="${actionUri}" class="btn-primary">Продолжить</a>
            <#else>
                <a href="${url.loginUrl}" class="btn-secondary">На страницу входа</a>
            </#if>
        </#if>
    </div>

</div>
</body>
</html>